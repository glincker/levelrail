package secretprovider

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"github.com/glincker/levelrail/internal/secretmask"
)

// ErrDecryptionFailed marks a secret whose KMS key the credentials cannot use.
var ErrDecryptionFailed = errors.New("provider could not decrypt the secret with its KMS key")

// ErrBinarySecret marks a SecretBinary value, which cannot become an environment variable.
var ErrBinarySecret = errors.New("secret holds binary data; only SecretString values are supported")

var regionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]{1,2}$`)

const awsSigningName = "secretsmanager"

// AWSCredentials are the parts of a stored aws_secrets_manager token.
type AWSCredentials struct {
	AccessKeyID, SecretAccessKey, SessionToken string
}

// ParseAWSCredentials splits "<access key id>:<secret access key>[:<session token>]".
// The error never echoes the input.
func ParseAWSCredentials(token string) (AWSCredentials, error) {
	// ref: 3e492180985f
	parts := strings.SplitN(token, ":", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" || (len(parts) == 3 && parts[2] == "") {
		return AWSCredentials{}, fmt.Errorf("aws credentials must be <access key id>:<secret access key>[:<session token>]")
	}
	c := AWSCredentials{AccessKeyID: parts[0], SecretAccessKey: parts[1]}
	if len(parts) == 3 {
		c.SessionToken = parts[2]
	}
	return c, nil
}

func (r Ref) awsString() string {
	s := fmt.Sprintf("%s%s/%s", SchemeAWSSM, r.Provider, r.Name)
	if r.JSONKey != "" {
		s += "#" + r.JSONKey
	}
	switch {
	case r.VersionStage != "":
		s += "?version_stage=" + r.VersionStage
	case r.VersionID != "":
		s += "?version_id=" + r.VersionID
	}
	return s
}

// parseAWSSM reads <provider>/<secret-id>[#json-key][?version_stage=S|version_id=V].
// The secret id is a name or an ARN and may itself contain slashes.
func parseAWSSM(rest string) (Ref, bool, error) {
	bad := func(msg string) (Ref, bool, error) { return Ref{}, true, errors.New(msg) }
	rest, query, _ := strings.Cut(rest, "?")
	rest, key, _ := strings.Cut(rest, "#")
	provider, id, found := strings.Cut(rest, "/")
	if !found || provider == "" || id == "" {
		return bad("reference must look like awssm://<provider>/<secret-id>[#json-key][?version_stage=...|version_id=...]")
	}
	ref := Ref{Type: TypeAWSSM, Provider: provider}
	var err error
	if ref.Name, err = url.PathUnescape(id); err != nil || ref.Name == "" || len(ref.Name) > 2048 || strings.ContainsAny(ref.Name, "\x00\r\n") {
		return bad("awssm secret id is not valid")
	}
	if ref.JSONKey, err = url.PathUnescape(key); err != nil || strings.ContainsAny(ref.JSONKey, "\x00\r\n") {
		return bad("awssm json key is not valid")
	}
	if query != "" {
		q, err := url.ParseQuery(query)
		if err != nil {
			return bad("awssm version options are not valid")
		}
		for k := range q {
			if k != "version_stage" && k != "version_id" {
				return bad("awssm reference only accepts version_stage or version_id")
			}
		}
		ref.VersionStage, ref.VersionID = q.Get("version_stage"), q.Get("version_id")
		if ref.VersionStage != "" && ref.VersionID != "" {
			return bad("give version_stage or version_id, not both")
		}
	}
	return ref, true, nil
}

// awsError is the JSON error body of an AWS JSON 1.1 call; its message is never surfaced.
type awsError struct {
	Type string `json:"__type"`
	Code string `json:"code"`
}

func (e awsError) name() string {
	n := e.Type
	if n == "" {
		n = e.Code
	}
	if i := strings.LastIndexAny(n, "#:"); i >= 0 {
		n = n[i+1:]
	}
	return n
}

// callAWS signs and sends one AWS JSON 1.1 call through the guarded client.
func (r *Resolver) callAWS(ctx context.Context, cfg Config, token, target string, payload any, t Tunables, out any) error {
	creds, err := ParseAWSCredentials(token)
	if err != nil {
		return fmt.Errorf("%s: %w", cfg.Type, err)
	}
	secretmask.AddOwned(cloudTokenMaskOwner(cfg), creds.SecretAccessKey)
	if creds.SessionToken != "" {
		secretmask.AddOwned(cloudTokenMaskOwner(cfg), creds.SessionToken)
	}
	base, selfHosted, err := r.endpoint(cfg)
	if err != nil {
		return err
	}
	if !r.limiter.allow(cfg.Type+"/"+cfg.Name, t.MaxRPS, r.now()) {
		return fmt.Errorf("%s: %w", cfg.Type, ErrRateLimited)
	}
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("%s: encode request", cfg.Type)
	}
	u := *base
	u.Path = strings.TrimSuffix(base.Path, "/") + "/"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%s: build request: %w", cfg.Type, err)
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", target)
	sum := sha256.Sum256(body)
	signingName := awsSigningName
	if cfg.Type == TypeAWSSSM {
		signingName = ssmSigningName
	}
	signer := v4.NewSigner()
	if err := signer.SignHTTP(ctx, aws.Credentials{AccessKeyID: creds.AccessKeyID, SecretAccessKey: creds.SecretAccessKey, SessionToken: creds.SessionToken},
		req, hex.EncodeToString(sum[:]), signingName, cfg.Region, r.now()); err != nil {
		return fmt.Errorf("%s: sign request", cfg.Type)
	}
	resp, err := httpClient(base, selfHosted, t.Timeout).Do(req)
	if err != nil {
		switch {
		case errors.Is(err, ErrRedirectBlocked), errors.Is(err, ErrBlockedAddress):
			return fmt.Errorf("%s: %w", cfg.Type, unwrapKnown(err))
		case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
			return unavailableError{fmt.Sprintf("%s: provider did not answer within %s", cfg.Type, t.Timeout)}
		}
		return unavailableError{fmt.Sprintf("%s: provider unreachable at %s", cfg.Type, base.Host)}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, t.MaxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("%s: read response: %w", cfg.Type, err)
	}
	if int64(len(raw)) > t.MaxResponseBytes {
		return fmt.Errorf("%s: response larger than %d bytes", cfg.Type, t.MaxResponseBytes)
	}
	if resp.StatusCode != http.StatusOK {
		return awsStatusError(cfg.Type, resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: unexpected response shape", cfg.Type)
	}
	return nil
}

func awsStatusError(typ string, status int, raw []byte) error {
	var e awsError
	_ = json.Unmarshal(raw, &e)
	switch name := e.name(); {
	case name == "ResourceNotFoundException" || name == "ParameterNotFound" || name == "ParameterVersionNotFound":
		return fmt.Errorf("%s: %w (%s)", typ, ErrNotFound, name)
	case name == "DecryptionFailure" || name == "KMSAccessDeniedException" || name == "InvalidKeyId":
		return fmt.Errorf("%s: %w (%s)", typ, ErrDecryptionFailed, name)
	case name == "AccessDeniedException" || name == "UnrecognizedClientException" || name == "InvalidSignatureException" ||
		name == "ExpiredTokenException" || name == "InvalidClientTokenId" || status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%s: %w (%s)", typ, ErrUnauthorized, orStatus(name, status))
	case name == "ThrottlingException" || name == "InternalServiceError" || status >= http.StatusInternalServerError:
		return unavailableError{fmt.Sprintf("%s: provider answered %s", typ, orStatus(name, status))}
	}
	return fmt.Errorf("%s: provider answered %s", typ, orStatus(e.name(), status))
}

func orStatus(name string, status int) string {
	if name != "" {
		return name
	}
	return fmt.Sprintf("HTTP %d", status)
}

func (r *Resolver) fetchAWSSM(ctx context.Context, cfg Config, token string, ref Ref, t Tunables) (string, error) {
	payload := map[string]string{"SecretId": ref.Name}
	if ref.VersionStage != "" {
		payload["VersionStage"] = ref.VersionStage
	}
	if ref.VersionID != "" {
		payload["VersionId"] = ref.VersionID
	}
	var out struct {
		SecretString *string `json:"SecretString"`
		SecretBinary *string `json:"SecretBinary"`
	}
	if err := r.callAWS(ctx, cfg, token, "secretsmanager.GetSecretValue", payload, t, &out); err != nil {
		return "", err
	}
	if out.SecretString == nil {
		if out.SecretBinary != nil {
			return "", fmt.Errorf("%s: %w", cfg.Type, ErrBinarySecret)
		}
		return "", fmt.Errorf("%s: %w", cfg.Type, ErrNotFound)
	}
	if ref.JSONKey == "" {
		return *out.SecretString, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(*out.SecretString), &fields); err != nil {
		return "", fmt.Errorf("%s: secret is not a JSON object, so a #key cannot be read", cfg.Type)
	}
	raw, ok := fields[ref.JSONKey]
	if !ok {
		return "", fmt.Errorf("%s: %w (key %q is not in the secret)", cfg.Type, ErrNotFound, ref.JSONKey)
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return "", fmt.Errorf("%s: %w (key %q is null)", cfg.Type, ErrNotFound, ref.JSONKey)
	}
	return string(raw), nil
}

// testAWSSM lists one secret name; it needs secretsmanager:ListSecrets and reads no value.
func (r *Resolver) testAWSSM(ctx context.Context, cfg Config, token string, t Tunables) error {
	return r.callAWS(ctx, cfg, token, "secretsmanager.ListSecrets", map[string]int{"MaxResults": 1}, t, nil)
}
