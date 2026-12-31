package k8sconn

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EKS token scheme: a presigned STS GetCallerIdentity URL, signed with the cluster
// name in x-k8s-aws-id, base64url encoded behind a fixed prefix.
const (
	eksTokenPrefix  = "k8s-aws-v1." //nolint:gosec // token scheme prefix, not a credential
	eksClusterHdr   = "x-k8s-aws-id"
	eksPresignTTL   = 60 * time.Second
	eksCacheMargin  = 30 * time.Second
	eksEmptyPayload = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	sigV4Algorithm  = "AWS4-HMAC-SHA256"
)

var (
	eksRegionRe  = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`) })
	eksClusterRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{0,99}$`) })
	eksKeyIDRe   = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Z0-9]{16,128}$`) })
)

const eksSecretMaxLen = 4096

// EKSCredentials is the static AWS identity Levelrail signs EKS tokens with.
type EKSCredentials struct {
	Region       string
	ClusterName  string
	KeyID        string
	Secret       string
	SessionToken string
}

// Validate checks shapes only, and its errors never repeat a value.
func (c EKSCredentials) Validate() error {
	switch {
	case !eksRegionRe().MatchString(c.Region):
		return errors.New("k8sconn: eks region is not a valid aws region")
	case !eksClusterRe().MatchString(c.ClusterName):
		return errors.New("k8sconn: eks cluster name is not valid")
	case !eksKeyIDRe().MatchString(c.KeyID):
		return errors.New("k8sconn: aws access key id is not valid")
	case c.Secret == "" || len(c.Secret) > eksSecretMaxLen || strings.ContainsAny(c.Secret, " \r\n\t"):
		return errors.New("k8sconn: aws secret access key is missing or malformed")
	case len(c.SessionToken) > eksSecretMaxLen || strings.ContainsAny(c.SessionToken, " \r\n\t"):
		return errors.New("k8sconn: aws session token is malformed")
	}
	return nil
}

// stsHost follows the partition: China regions use the .com.cn domain, GovCloud keeps .com.
func stsHost(region string) string {
	if strings.HasPrefix(region, "cn-") {
		return "sts." + region + ".amazonaws.com.cn"
	}
	return "sts." + region + ".amazonaws.com"
}

// EKSHostAllowed reports whether a server URL looks like an EKS API endpoint, so a
// signed token is never sent to an arbitrary host.
func EKSHostAllowed(server string) bool {
	u, err := ParseServer(server)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".eks.amazonaws.com") || strings.HasSuffix(h, ".eks.amazonaws.com.cn")
}

func eksCacheKey(c EKSCredentials) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{c.Region, c.ClusterName, c.KeyID, c.Secret, c.SessionToken}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// EKSForget drops one identity's cached token, for disconnect.
func EKSForget(c EKSCredentials) {
	eksCacheMu.Lock()
	defer eksCacheMu.Unlock()
	delete(eksCache, eksCacheKey(c))
}

// EKSToken mints one bearer token valid for the presign window.
func EKSToken(c EKSCredentials, now time.Time) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	u := presignV4(presignInput{
		Method: "GET", Host: stsHost(c.Region), Path: "/",
		Query:         map[string]string{"Action": "GetCallerIdentity", "Version": "2011-06-15"},
		SignedHeaders: map[string]string{eksClusterHdr: c.ClusterName},
		PayloadHash:   eksEmptyPayload, Service: "sts", Region: c.Region,
		KeyID: c.KeyID, Secret: c.Secret, SessionToken: c.SessionToken,
		Now: now, Expires: eksPresignTTL,
	})
	return eksTokenPrefix + base64.RawURLEncoding.EncodeToString([]byte(u)), nil
}

type cachedEKSToken struct {
	token string
	until time.Time
}

var (
	eksCacheMu sync.Mutex
	eksCache   = map[string]cachedEKSToken{}
)

// EKSTokenCached reuses a token until 30s before it expires. The key is a hash of the
// whole identity, so a rotated secret never serves a stale token and no secret is held as a key.
func EKSTokenCached(c EKSCredentials, now time.Time) (string, error) {
	key := eksCacheKey(c)
	eksCacheMu.Lock()
	defer eksCacheMu.Unlock()
	for k, e := range eksCache {
		if !now.Before(e.until) {
			delete(eksCache, k)
		}
	}
	if e, ok := eksCache[key]; ok && now.Before(e.until) {
		return e.token, nil
	}
	tok, err := EKSToken(c, now)
	if err != nil {
		return "", err
	}
	eksCache[key] = cachedEKSToken{token: tok, until: now.Add(eksPresignTTL - eksCacheMargin)}
	return tok, nil
}

type presignInput struct {
	Method        string
	Host          string
	Path          string
	Query         map[string]string
	SignedHeaders map[string]string
	PayloadHash   string
	Service       string
	Region        string
	KeyID         string
	Secret        string
	SessionToken  string
	Now           time.Time
	Expires       time.Duration
}

// presignV4 builds a SigV4 query-string presigned URL. The host header is always signed.
func presignV4(in presignInput) string {
	now := in.Now.UTC()
	stamp := now.Format("20060102T150405Z")
	date := now.Format("20060102")
	scope := date + "/" + in.Region + "/" + in.Service + "/aws4_request"

	headers := map[string]string{"host": in.Host}
	for k, v := range in.SignedHeaders {
		headers[strings.ToLower(k)] = strings.TrimSpace(v)
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	signed := strings.Join(names, ";")

	q := map[string]string{
		"X-Amz-Algorithm": sigV4Algorithm, "X-Amz-Credential": in.KeyID + "/" + scope,
		"X-Amz-Date": stamp, "X-Amz-Expires": strconv.Itoa(int(in.Expires / time.Second)), "X-Amz-SignedHeaders": signed,
	}
	if in.SessionToken != "" {
		q["X-Amz-Security-Token"] = in.SessionToken
	}
	for k, v := range in.Query {
		q[k] = v
	}
	canonQuery := canonicalQuery(q)

	var hb strings.Builder
	for _, n := range names {
		hb.WriteString(n + ":" + headers[n] + "\n")
	}
	canonReq := strings.Join([]string{in.Method, in.Path, canonQuery, hb.String(), signed, in.PayloadHash}, "\n")
	reqHash := sha256.Sum256([]byte(canonReq))
	toSign := strings.Join([]string{sigV4Algorithm, stamp, scope, hex.EncodeToString(reqHash[:])}, "\n")
	sig := sigV4Signature(in.Secret, date, in.Region, in.Service, toSign)
	return "https://" + in.Host + in.Path + "?" + canonQuery + "&X-Amz-Signature=" + sig
}

// sigV4Signature derives the signing key and signs the string to sign.
func sigV4Signature(secret, date, region, service, stringToSign string) string {
	k := hmacSHA256([]byte("AWS4"+secret), date)
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, service)
	k = hmacSHA256(k, "aws4_request")
	return hex.EncodeToString(hmacSHA256(k, stringToSign))
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write([]byte(msg))
	return m.Sum(nil)
}

func canonicalQuery(q map[string]string) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, awsEncode(k)+"="+awsEncode(q[k]))
	}
	return strings.Join(parts, "&")
}

// awsEncode is RFC 3986 encoding with uppercase hex, which SigV4 requires.
func awsEncode(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
