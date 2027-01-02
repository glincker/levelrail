package backup

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/glincker/levelrail/kit/netguard"
)

// Steps of a draft destination check, in the order they run.
const (
	CheckStepReach    = "reach"
	CheckStepSignIn   = "sign_in"
	CheckStepWrite    = "write"
	CheckStepReadBack = "read_back"
	CheckStepDelete   = "delete"
)

// Step outcomes.
const (
	CheckOK      = "ok"
	CheckFailed  = "failed"
	CheckSkipped = "skipped"
)

var checkStepOrder = []string{CheckStepReach, CheckStepSignIn, CheckStepWrite, CheckStepReadBack, CheckStepDelete}

// CheckStep is one named stage of a draft check.
type CheckStep struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// CheckReport is the answer of a draft check. Its texts are fixed: they never carry the
// endpoint's own words, so no address or credential can ride along.
type CheckReport struct {
	OK      bool              `json:"ok"`
	Steps   []CheckStep       `json:"steps"`
	Fields  map[string]string `json:"fields,omitempty"`
	Message string            `json:"message,omitempty"`
	// Code names the failure so a client can translate Message; Setting is the one it asks to change.
	Code      string `json:"code,omitempty"`
	Setting   string `json:"setting,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
}

// draftObjects is what a check needs from a non S3 destination.
type draftObjects interface {
	Upload(ctx context.Context, dest Destination, key string, r io.Reader, size int64) error
	Download(ctx context.Context, dest Destination, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, dest Destination, key string) error
}

var _ draftObjects = Routed{}

var (
	errReadBackMismatch = errors.New("backup: object read back did not match what was written")
	errNoDraftObjects   = errors.New("backup: this destination cannot be checked on this control plane")
)

type draftOps struct {
	signIn func() error
	write  func() error
	read   func() ([]byte, error)
	remove func(context.Context) error
}

// CheckDraft writes, reads back and deletes a tiny object at an unsaved destination.
// allowPrivate applies to S3 only: the other kinds keep their own network settings.
func (t *TargetTester) CheckDraft(ctx context.Context, dest Destination, allowPrivate bool) CheckReport {
	// ref: 3979b325285c
	start := time.Now()
	key := ".levelrail-probe-" + strconv.FormatInt(start.UnixNano(), 36)
	ops, err := t.draftOps(ctx, dest, key, allowPrivate)
	stage := CheckStepReach
	if err == nil {
		stage, err = runDraft(ctx, ops)
	}
	rep := CheckReport{OK: err == nil, LatencyMs: time.Since(start).Milliseconds()}
	var field, message string
	if err != nil {
		stage, rep.Code, field, message = classifyDraftError(dest, stage, err)
		rep.Message = message
		if rep.Code == codeAddressPrivate {
			rep.Setting = privateNetworkSetting(dest)
		}
		if field != "" {
			rep.Fields = map[string]string{field: message}
		}
	}
	status := CheckOK
	for _, name := range checkStepOrder {
		switch {
		case err != nil && name == stage:
			rep.Steps = append(rep.Steps, CheckStep{Name: name, Status: CheckFailed})
			status = CheckSkipped
		default:
			rep.Steps = append(rep.Steps, CheckStep{Name: name, Status: status})
		}
	}
	return rep
}

func runDraft(ctx context.Context, ops draftOps) (string, error) {
	if ops.signIn != nil {
		if err := ops.signIn(); err != nil {
			return CheckStepSignIn, err
		}
	}
	remove, cleanup := probeRemover(ctx, ops.remove)
	defer cleanup()
	if err := ops.write(); err != nil {
		return CheckStepWrite, err
	}
	got, err := ops.read()
	if err == nil && string(got) != "ok" {
		err = errReadBackMismatch
	}
	if err != nil {
		return CheckStepReadBack, err
	}
	if err := remove(); err != nil {
		return CheckStepDelete, err
	}
	return "", nil
}

func (t *TargetTester) draftOps(ctx context.Context, dest Destination, key string, allowPrivate bool) (draftOps, error) {
	readAll := func(rc io.ReadCloser, err error) ([]byte, error) {
		if err != nil {
			return nil, err
		}
		defer func() { _ = rc.Close() }()
		return io.ReadAll(io.LimitReader(rc, 64))
	}
	if isPlainS3(dest) {
		client, err := newCheckedS3Client(ctx, dest, allowPrivate)
		if err != nil {
			return draftOps{}, err
		}
		bucket := aws.String(dest.Bucket)
		return draftOps{
			signIn: func() error {
				_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: bucket})
				return err
			},
			write: func() error {
				_, err := client.PutObject(ctx, &s3.PutObjectInput{Bucket: bucket, Key: aws.String(key), Body: strings.NewReader("ok")})
				return err
			},
			read: func() ([]byte, error) {
				out, err := client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: aws.String(key)})
				if err != nil {
					return nil, err
				}
				return readAll(out.Body, nil)
			},
			remove: func(ctx context.Context) error {
				_, err := client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: bucket, Key: aws.String(key)})
				return err
			},
		}, nil
	}
	objects, ok := t.Tester.(draftObjects)
	if !ok {
		return draftOps{}, errNoDraftObjects
	}
	return draftOps{
		write: func() error { return objects.Upload(ctx, dest, key, strings.NewReader("ok"), 2) },
		read:  func() ([]byte, error) { return readAll(objects.Download(ctx, dest, key)) },
		remove: func(ctx context.Context) error {
			return objects.Delete(ctx, dest, key)
		},
	}, nil
}

// newCheckedS3Client is newS3Client with the egress guard: the address is whatever a user typed.
func newCheckedS3Client(ctx context.Context, dest Destination, allowPrivate bool) (*s3.Client, error) {
	client, err := newS3Client(ctx, dest)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: checkDialControl(allowPrivate)}
	guarded := awshttp.NewBuildableClient().WithTransportOptions(func(tr *http.Transport) {
		tr.Proxy = nil
		tr.DialContext = netguard.LiveDial(dialer)
		tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	})
	opts := client.Options()
	return s3.New(opts, func(o *s3.Options) {
		o.HTTPClient = guarded
		o.RetryMaxAttempts = 1
		o.Retryer = aws.NopRetryer{}
	}), nil
}

func checkDialControl(allowPrivate bool) func(string, string, syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return fmt.Errorf("%w: unreadable dial address", netguard.ErrBlockedAddress)
		}
		if netguard.Refused(ap.Addr(), allowPrivate) || alwaysBlockedWebDAV(ap.Addr()) || (!allowPrivate && netguard.OwnAddressRefused(address)) {
			return netguard.ErrBlockedAddress
		}
		return nil
	}
}

func privateNetworkSetting(dest Destination) string {
	switch {
	case dest.IsWebDAV():
		return "backup.webdav_allow_private_networks"
	case dest.IsSFTP():
		return "backup.sftp_allow_private_networks"
	case dest.IsAzure():
		return "backup.azure_allow_private_networks"
	}
	return "backup.s3_allow_private_networks"
}

const codeAddressPrivate = "address_private"

// classifyDraftError turns a failure into the step it belongs to, its code, the form field to mark and a fixed sentence.
func classifyDraftError(dest Destination, stage string, err error) (string, string, string, string) {
	text := err.Error()
	var respErr *smithyhttp.ResponseError
	var pathErr *fs.PathError
	var certErr *tls.CertificateVerificationError
	var opErr *net.OpError
	var dnsErr *net.DNSError
	keyField := "secret_access_key"
	if dest.IsSFTP() && dest.PrivateKey != "" {
		keyField = "private_key"
	}
	status := 0
	if errors.As(err, &respErr) {
		status = respErr.HTTPStatusCode()
	}
	signedOut := status == http.StatusUnauthorized || status == http.StatusForbidden || strings.Contains(text, "authentication rejected") ||
		strings.Contains(text, "ssh: unable to authenticate")
	switch {
	case errors.Is(err, errNoDraftObjects):
		return stage, "untestable", "", "This destination type cannot be tested on this server."
	case errors.Is(err, netguard.ErrBlockedAddress):
		return CheckStepReach, codeAddressPrivate, "endpoint", "That address is on a private or reserved network and is refused. Turn on " + privateNetworkSetting(dest) + " if it is yours; metadata and link-local addresses stay refused."
	case errors.Is(err, ErrSFTPHostKeyMismatch):
		return CheckStepReach, "host_key_mismatch", "host_key", "The server presented a different host key than the pinned one. Scan it again and check the fingerprint."
	case errors.As(err, &certErr):
		return CheckStepReach, "tls_untrusted", "endpoint", "The server's TLS certificate is not trusted."
	case signedOut && (stage == CheckStepWrite || stage == CheckStepReadBack || stage == CheckStepDelete) && status != 0:
		return stage, "not_allowed_" + draftStage(stage), keyField, "The key is accepted but is not allowed to " + draftVerb(stage) + " files here."
	case signedOut:
		return CheckStepSignIn, "sign_in_refused", keyField, "The sign in was refused: check the username or access key and the secret."
	case status == http.StatusMovedPermanently || (status == http.StatusBadRequest && isPlainS3(dest)):
		return stage, "region_wrong", "region", "The request was refused, usually because the bucket is in another region."
	case status == http.StatusNotFound || strings.Contains(text, "the container does not exist"):
		return CheckStepSignIn, "bucket_missing", "bucket", "That bucket or container does not exist here: check its name."
	case errors.Is(err, ErrNotS3Endpoint) || errors.Is(err, errReadBackMismatch):
		return stage, "not_storage_api", "endpoint", "The address did not return what was written: check it is the storage API, not a web console."
	case errors.As(err, &dnsErr):
		return CheckStepReach, "host_not_found", "endpoint", "That host name could not be found."
	case errors.As(err, &opErr) || errors.Is(err, context.DeadlineExceeded):
		return CheckStepReach, "no_answer", "endpoint", "No answer from that address: check the host and port."
	case errors.As(err, &pathErr) || errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist):
		return stage, "folder_unwritable", "bucket", "The folder is missing or the server cannot write to it."
	case dest.IsShare() && strings.Contains(text, "mount"):
		return CheckStepReach, "share_mount", "share_id", "The network share could not be mounted: check the share."
	case dest.IsWebDAV() && (strings.Contains(text, " 404") || strings.Contains(text, " 409")):
		return stage, "folder_missing", "bucket", "That folder does not exist on the server."
	}
	return stage, "refused_" + draftStage(stage), "", "The destination refused to " + draftVerb(stage) + " the test file."
}

// draftStage folds the stages without a file operation into write.
func draftStage(stage string) string {
	if stage == CheckStepReadBack || stage == CheckStepDelete {
		return stage
	}
	return CheckStepWrite
}

func draftVerb(stage string) string {
	return strings.ReplaceAll(draftStage(stage), "_", " ")
}
