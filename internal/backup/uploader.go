package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/glincker/levelrail/kit/netguard"
)

// s3AbortTimeout bounds removing the parts of a failed upload.
const s3AbortTimeout = 15 * time.Second

// S3Uploader is the real Uploader: every backup target this codebase
// supports (AWS, R2, and any other S3-compatible custom endpoint) speaks
// the same REST API, so one implementation covers all three, driven
// entirely by the Provider/Endpoint distinction already captured on
// Destination.
//
// A new S3 client is built per Upload call rather than cached on the
// struct: Destination carries live, per-target credentials resolved
// fresh from internal/secrets on every backup run (see Runner), and a
// target's bucket, region, or endpoint can change between runs too.
// Backups are infrequent (the default schedule is once a day, see
// store.BackupTarget's own docs), so the cost of rebuilding a client
// each time is not worth the complexity of a cache that would need
// invalidating whenever a target's settings change.
type S3Uploader struct{}

// Upload writes r to dest.Bucket under key using the AWS SDK's S3
// upload manager rather than a raw PutObject call, because size is
// frequently -1 here: Runner streams a database dump straight from a.
func (S3Uploader) Upload(ctx context.Context, dest Destination, key string, r io.Reader, _ int64) error {
	client, err := newS3Client(ctx, dest)
	if err != nil {
		return fmt.Errorf("backup: upload to %q: %w", dest.Bucket, err)
	}

	// The manager aborts on the upload's own context, which a cancel has already ended, so Upload aborts itself.
	uploader := manager.NewUploader(client, func(u *manager.Uploader) { u.LeavePartsOnError = true }) //nolint:staticcheck // feature/s3/manager is deprecated in favor of transfermanager, which does not yet support an unbounded io.Reader body; see this method's doc comment

	input := &s3.PutObjectInput{
		Bucket: aws.String(dest.Bucket),
		Key:    aws.String(key),
		Body:   newThrottledReader(ctx, r, currentUploadLimit()),
	}

	if _, err := uploader.Upload(ctx, input); err != nil { //nolint:staticcheck // same deprecation as NewUploader above
		var partial manager.MultiUploadFailure
		if errors.As(err, &partial) {
			abortUpload(ctx, client, dest.Bucket, key, partial.UploadID())
		}
		return fmt.Errorf("backup: upload to %q: %w", dest.Bucket, err)
	}
	return nil
}

// abortUpload removes the parts of a failed multipart upload, which the bucket would otherwise keep and bill.
func abortUpload(ctx context.Context, client *s3.Client, bucket, key, uploadID string) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s3AbortTimeout)
	defer cancel()
	if _, err := client.AbortMultipartUpload(actx, &s3.AbortMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(key), UploadId: aws.String(uploadID),
	}); err != nil {
		slog.Warn("backup: parts of a failed upload were left in the bucket", slog.String("bucket", bucket),
			slog.String("key", key), slog.String("upload_id", uploadID), slog.String("error", err.Error()))
	}
}

// newS3Client builds an S3 client scoped to a single Destination:
// static credentials from dest (never the ambient environment or an
// instance role, since these are a specific target's own keys, not
// this process's own AWS identity) and, when dest.Endpoint is set, that
// endpoint in place of AWS's own per-region resolver.
//
// dest.Provider is deliberately not consulted here for anything beyond
// what dest.Endpoint already encodes: Destination's own doc comment
// establishes Endpoint as the final authority whenever it is non-empty,
// so branching on Provider as well would just create two sources of
// truth that could disagree. Path-style addressing is instead keyed off
// "is a custom endpoint set at all", which is the actual reason it is
// needed: R2, MinIO, Backblaze B2, and every other non-AWS S3-compatible
// service in practice expects <endpoint>/<bucket>/<key> rather than
// AWS's <bucket>.<endpoint>/<key> virtual-hosted form, and AWS itself
// (empty Endpoint) is untouched by this and keeps its default
// virtual-hosted resolution.
func newS3Client(ctx context.Context, dest Destination) (*s3.Client, error) {
	if dest.IsAzure() || dest.IsCloudDrive() {
		return nil, ErrNotS3Destination
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx,
		awsconfig.WithRegion(dest.Region),
		awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			dest.AccessKeyID, dest.SecretAccessKey, "",
		)),
	)
	if err != nil {
		return nil, fmt.Errorf("load client config: %w", err)
	}

	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.HTTPClient = savedTargetHTTPClient(cfg.HTTPClient)
		if dest.Endpoint != "" {
			o.BaseEndpoint = aws.String(dest.Endpoint)
			o.UsePathStyle = true
		}
	}), nil
}

// savedTargetHTTPClient puts the egress guard under the SDK's client: private and
// loopback stay reachable, metadata, link-local and unspecified never are. No env
// proxy, which would hide the dialled address, as for the other guarded clients.
func savedTargetHTTPClient(configured aws.HTTPClient) aws.HTTPClient {
	base, ok := configured.(*awshttp.BuildableClient)
	if !ok {
		base = awshttp.NewBuildableClient()
	}
	dialer := base.GetDialer()
	dialer.Control = checkDialControl(true)
	return base.WithTransportOptions(func(tr *http.Transport) {
		tr.Proxy = nil
		tr.DialContext = netguard.LiveDial(dialer)
	})
}
