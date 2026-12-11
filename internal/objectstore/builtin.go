package objectstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// BuiltinRegion is the signing region of the built-in gateway.
const BuiltinRegion = "us-east-1"

// BuiltinSettingsReader is implemented by stores that know the built-in public host.
type BuiltinSettingsReader interface {
	PublicObjectHost(ctx context.Context) (string, error)
}

// ErrNoPublicEndpoint means a presigned URL was asked for but nothing outside the host can reach the gateway.
var ErrNoPublicEndpoint = errors.New("objectstore: presigned URLs are not available for built-in object storage yet")

// NewLoopbackClient dials loopback addresses only and follows no redirects, for the built-in gateway.
func NewLoopbackClient() *http.Client {
	// ref: 8e27bf574bf4
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return nil, fmt.Errorf("objectstore: gateway address %q: %w", address, err)
				}
				if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
					return nil, fmt.Errorf("objectstore: refusing non-loopback gateway address %q", host)
				}
				return dialer.DialContext(ctx, network, address)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// NewKeyPair returns a random access key id and secret for one built-in account.
func NewKeyPair() (accessKeyID, secret string, err error) {
	buf := make([]byte, 35)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("objectstore: generate key pair: %w", err)
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	return "LR" + enc.EncodeToString(buf[:10]), enc.EncodeToString(buf[10:]), nil
}

// Account is one gateway account.
type Account struct {
	Access string
	Secret string
}

// BucketOwner pairs a gateway bucket with the account that owns it.
type BucketOwner struct {
	Name  string
	Owner string
}

// Admin drives the built-in gateway's account and bucket admin API with the root credential.
type Admin struct {
	Endpoint string
	Root     Account
	HTTP     *http.Client
}

type accountXML struct {
	XMLName xml.Name `xml:"Account"`
	Access  string   `xml:"Access"`
	Secret  string   `xml:"Secret"`
	Role    string   `xml:"Role"`
}

type mutablePropsXML struct {
	XMLName xml.Name `xml:"MutableProps"`
	Secret  string   `xml:"Secret"`
}

// ListAccounts returns the access key ids of every account.
func (a *Admin) ListAccounts(ctx context.Context) ([]string, error) {
	body, err := a.do(ctx, "/list-users", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Accounts []struct {
			Access string `xml:"Access"`
		} `xml:"Accounts"`
	}
	if err := xml.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("objectstore: decode account list: %w", err)
	}
	out := make([]string, 0, len(res.Accounts))
	for _, acc := range res.Accounts {
		out = append(out, acc.Access)
	}
	return out, nil
}

// CreateAccount adds a plain user account.
func (a *Admin) CreateAccount(ctx context.Context, acc Account) error {
	body, err := xml.Marshal(accountXML{Access: acc.Access, Secret: acc.Secret, Role: "user"}) //nolint:gosec // the admin API takes the secret in the request body
	if err != nil {
		return fmt.Errorf("objectstore: encode account: %w", err)
	}
	_, err = a.do(ctx, "/create-user", nil, nil, body)
	return err
}

// SetAccountSecret replaces an account's secret.
func (a *Admin) SetAccountSecret(ctx context.Context, acc Account) error {
	body, err := xml.Marshal(mutablePropsXML{Secret: acc.Secret}) //nolint:gosec // the admin API takes the secret in the request body
	if err != nil {
		return fmt.Errorf("objectstore: encode account: %w", err)
	}
	_, err = a.do(ctx, "/update-user", url.Values{"access": {acc.Access}}, nil, body)
	return err
}

// DeleteAccount removes an account.
func (a *Admin) DeleteAccount(ctx context.Context, access string) error {
	_, err := a.do(ctx, "/delete-user", url.Values{"access": {access}}, nil, nil)
	return err
}

// ListBuckets returns every gateway bucket with its owner.
func (a *Admin) ListBuckets(ctx context.Context) ([]BucketOwner, error) {
	body, err := a.do(ctx, "/list-buckets", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Buckets []struct {
			Name  string `xml:"Name"`
			Owner string `xml:"Owner"`
		} `xml:"Buckets"`
	}
	if err := xml.Unmarshal(body, &res); err != nil {
		return nil, fmt.Errorf("objectstore: decode bucket list: %w", err)
	}
	out := make([]BucketOwner, 0, len(res.Buckets))
	for _, b := range res.Buckets {
		out = append(out, BucketOwner{Name: b.Name, Owner: b.Owner})
	}
	return out, nil
}

// CreateBucket creates a bucket owned by owner.
func (a *Admin) CreateBucket(ctx context.Context, name, owner string) error {
	_, err := a.do(ctx, "/"+url.PathEscape(name)+"/create", nil, map[string]string{"x-vgw-owner": owner}, nil)
	return err
}

// SetBucketOwner moves a bucket to owner.
func (a *Admin) SetBucketOwner(ctx context.Context, name, owner string) error {
	_, err := a.do(ctx, "/change-bucket-owner", url.Values{"bucket": {name}, "owner": {owner}}, nil, nil)
	return err
}

func (a *Admin) do(ctx context.Context, path string, query url.Values, headers map[string]string, body []byte) ([]byte, error) {
	target := strings.TrimRight(a.Endpoint, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPatch, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("objectstore: admin request %s: %w", path, err)
	}
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	req.Header.Set("X-Amz-Content-Sha256", hash)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	creds := aws.Credentials{AccessKeyID: a.Root.Access, SecretAccessKey: a.Root.Secret}
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, hash, "s3", BuiltinRegion, time.Now()); err != nil {
		return nil, fmt.Errorf("objectstore: sign admin request %s: %w", path, err)
	}
	client := a.HTTP
	if client == nil {
		client = NewLoopbackClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("objectstore: admin request %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("objectstore: read admin response %s: %w", path, err)
	}
	if resp.StatusCode >= 300 {
		var apiErr struct {
			Code string `xml:"Code"`
		}
		_ = xml.Unmarshal(out, &apiErr)
		// Only the code is reported: an error body can echo the request.
		return nil, fmt.Errorf("objectstore: admin request %s: status %d %s", path, resp.StatusCode, apiErr.Code)
	}
	return out, nil
}

func ignoreAPICodes(err error, codes ...string) error {
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		for _, c := range codes {
			if apiErr.ErrorCode() == c {
				return nil
			}
		}
	}
	return err
}

// DeleteBucketPolicy removes any bucket policy; none is success.
func (c *Client) DeleteBucketPolicy(ctx context.Context) error {
	_, err := c.s3.DeleteBucketPolicy(ctx, &s3.DeleteBucketPolicyInput{Bucket: aws.String(c.bucket)})
	if err = ignoreAPICodes(err, "NoSuchBucketPolicy"); err != nil {
		return fmt.Errorf("objectstore: delete bucket policy: %w", err)
	}
	return nil
}

// DeleteCORS removes the bucket CORS configuration; none is success.
func (c *Client) DeleteCORS(ctx context.Context) error {
	_, err := c.s3.DeleteBucketCors(ctx, &s3.DeleteBucketCorsInput{Bucket: aws.String(c.bucket)})
	if err = ignoreAPICodes(err, "NoSuchCORSConfiguration"); err != nil {
		return fmt.Errorf("objectstore: delete cors: %w", err)
	}
	return nil
}

// ErrBucketNotEmpty means the gateway refused to remove a bucket that still holds objects.
var ErrBucketNotEmpty = errors.New("objectstore: bucket is not empty")

// ResetACL makes the bucket private; ownership settings that disable ACLs already mean private.
func (c *Client) ResetACL(ctx context.Context) error {
	_, err := c.s3.PutBucketAcl(ctx, &s3.PutBucketAclInput{Bucket: aws.String(c.bucket), ACL: types.BucketCannedACLPrivate})
	if err = ignoreAPICodes(err, "AccessControlListNotSupported"); err != nil {
		return fmt.Errorf("objectstore: reset bucket acl: %w", err)
	}
	return nil
}

// DeleteBucket removes the empty bucket; a missing bucket is success.
func (c *Client) DeleteBucket(ctx context.Context) error {
	_, err := c.s3.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(c.bucket)})
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode() == "BucketNotEmpty" {
		return ErrBucketNotEmpty
	}
	if err = ignoreAPICodes(err, "NoSuchBucket"); err != nil {
		return fmt.Errorf("objectstore: delete bucket: %w", err)
	}
	return nil
}
