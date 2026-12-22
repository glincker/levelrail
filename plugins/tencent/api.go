package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	// defaultBase is empty so every call goes to https://<service>.<region>.tencentcloudapi.com.
	defaultBase  = ""
	apiVersion   = "2017-03-12"
	algorithm    = "TC3-HMAC-SHA256"
	contentType  = "application/json; charset=utf-8"
	maxBody      = 4 << 20
	readRetries  = 3
	backoffStart = 250 * time.Millisecond
	maxBackoff   = 5 * time.Second
	httpTimeout  = 60 * time.Second
	hostSuffix   = ".tencentcloudapi.com"
	svcCVM       = "cvm"
	svcVPC       = "vpc"
	svcCBS       = "cbs"
	svcTAT       = "tat"
	svcBilling   = "billing"
)

// versions holds the API version of each service that does not share the CVM and VPC one.
var versions = map[string]string{svcTAT: "2020-10-28", svcBilling: "2018-07-09"}

func versionFor(service string) string {
	if v, ok := versions[service]; ok {
		return v
	}
	return apiVersion
}

// regions are the international regions this plugin offers. Mainland China regions are left out on purpose.
// Each needs its cvm host in plugin.yaml.
var regions = []struct{ id, name string }{
	{"ap-singapore", "Singapore"}, {"ap-hongkong", "Hong Kong"}, {"ap-tokyo", "Tokyo"},
	{"na-siliconvalley", "Silicon Valley"}, {"na-ashburn", "Virginia"}, {"eu-frankfurt", "Frankfurt"},
	{"ap-jakarta", "Jakarta"},
}

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9]{8,64}$`)
	instPattern = regexp.MustCompile(`^ins-[a-z0-9]{4,40}$`)
	errBadCred  = errors.New("credential must be JSON with secret_id and secret_key")
)

func regionOK(r string) error {
	for _, x := range regions {
		if x.id == r {
			return nil
		}
	}
	return status.Error(codes.InvalidArgument, "region is not one this plugin offers, such as ap-singapore")
}

// creds is the per call credential: a JSON object, never stored or logged.
type creds struct {
	SecretID      string `json:"secret_id"`
	SecretKey     string `json:"secret_key"`
	RegionDefault string `json:"region_default"`
}

func parseCreds(raw []byte) (creds, error) {
	var c creds
	if err := json.Unmarshal(raw, &c); err != nil {
		return creds{}, errBadCred
	}
	c.SecretID, c.SecretKey = strings.TrimSpace(c.SecretID), strings.TrimSpace(c.SecretKey)
	c.RegionDefault = strings.TrimSpace(c.RegionDefault)
	if !idPattern.MatchString(c.SecretID) || c.SecretKey == "" || strings.ContainsAny(c.SecretKey, " \t\r\n") {
		return creds{}, errBadCred
	}
	if c.RegionDefault != "" && regionOK(c.RegionDefault) != nil {
		return creds{}, errBadCred
	}
	return c, nil
}

// secrets lists every value that must never appear in text leaving the plugin.
func (c creds) secrets() []string { return []string{c.SecretKey, c.SecretID} }

// home is the region used for calls that are not about one region.
func (c creds) home() string {
	if c.RegionDefault != "" {
		return c.RegionDefault
	}
	return regions[0].id
}

type client struct {
	base  string
	httpc *http.Client
	sleep func(context.Context, time.Duration) error
	now   func() time.Time
}

func newClient(base string) *client {
	return &client{base: strings.TrimRight(base, "/"), httpc: &http.Client{Timeout: httpTimeout}, sleep: sleepCtx, now: time.Now}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// globalHosts serve every region from one international host, which keeps the egress list within the manifest cap.
var globalHosts = map[string]bool{svcVPC: true, svcCBS: true, svcTAT: true, svcBilling: true}

func hostFor(service, region string) string {
	if globalHosts[service] {
		return service + ".intl" + hostSuffix
	}
	return service + "." + region + hostSuffix
}

func (cl *client) baseFor(service, region string) string {
	if cl.base != "" {
		return cl.base
	}
	return "https://" + hostFor(service, region)
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func hmacSHA256(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))
	return m.Sum(nil)
}

const signedHeaders = "content-type;host"

// signTC3 returns the Authorization header value. Only the key signs, the id travels in the Credential scope.
func signTC3(c creds, service, host string, ts int64, payload []byte) string {
	date := time.Unix(ts, 0).UTC().Format("2006-01-02")
	canonical := strings.Join([]string{
		"POST", "/", "",
		"content-type:" + contentType + "\nhost:" + host + "\n",
		signedHeaders, sha256Hex(payload),
	}, "\n")
	scope := date + "/" + service + "/tc3_request"
	toSign := algorithm + "\n" + strconv.FormatInt(ts, 10) + "\n" + scope + "\n" + sha256Hex([]byte(canonical))
	k := hmacSHA256([]byte("TC3"+c.SecretKey), date)
	k = hmacSHA256(k, service)
	k = hmacSHA256(k, "tc3_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))
	return algorithm + " Credential=" + c.SecretID + "/" + scope + ", SignedHeaders=" + signedHeaders + ", Signature=" + sig
}

type reply struct {
	code    int
	body    []byte
	service string // with action, what was called, so a permission error can name it
	action  string
}

type apiErr struct {
	Code    string
	Message string
}

// errOf reads Response.Error: Tencent answers API errors with HTTP 200.
func errOf(r reply) apiErr {
	var env struct {
		Response struct {
			Error apiErr `json:"Error"`
		} `json:"Response"`
	}
	_ = json.Unmarshal(r.body, &env)
	return env.Response.Error
}

func (r reply) ok() bool { return r.code >= 200 && r.code < 300 && errOf(r).Code == "" }

// call sends one signed request. Only reads (retry true) wait out throttling; a write is never repeated here.
func (cl *client) call(ctx context.Context, c creds, service, region, action string, params any, retry bool) (reply, error) {
	payload, err := json.Marshal(params)
	if err != nil || params == nil {
		payload = []byte("{}")
	}
	target := cl.baseFor(service, region) + "/"
	host := hostFor(service, region)
	delay := backoffStart
	for attempt := 0; ; attempt++ {
		ts := cl.now().Unix()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
		if err != nil {
			return reply{}, status.Error(codes.Internal, "could not build the request")
		}
		req.Host = host
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("X-TC-Action", action)
		req.Header.Set("X-TC-Version", versionFor(service))
		if region != "" {
			req.Header.Set("X-TC-Region", region)
		}
		req.Header.Set("X-TC-Timestamp", strconv.FormatInt(ts, 10))
		req.Header.Set("Authorization", signTC3(c, service, host, ts, payload))
		resp, err := cl.httpc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return reply{}, status.FromContextError(ctx.Err()).Err()
			}
			return reply{}, status.Error(codes.Unavailable, "Tencent Cloud could not be reached")
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		_ = resp.Body.Close()
		if rerr != nil {
			return reply{}, status.Error(codes.Unavailable, "Tencent Cloud response was cut short")
		}
		r := reply{code: resp.StatusCode, body: data, service: service, action: action}
		if throttled(r) && retry && attempt < readRetries {
			if err := cl.sleep(ctx, delay); err != nil {
				return reply{}, status.FromContextError(err).Err()
			}
			delay = min(delay*2, maxBackoff)
			continue
		}
		return r, nil
	}
}

func throttled(r reply) bool {
	c := errOf(r).Code
	return r.code == http.StatusTooManyRequests || strings.HasPrefix(c, "RequestLimitExceeded") || c == "LimitExceeded.ThrottlingError"
}

func authCode(code string) bool {
	return strings.HasPrefix(code, "AuthFailure") && code != "AuthFailure.UnauthorizedOperation"
}

func permPrefix(code string) bool { return strings.HasPrefix(code, "UnauthorizedOperation") }

func permCode(code string) bool {
	return code == "AuthFailure.UnauthorizedOperation" || permPrefix(code) || strings.HasPrefix(code, "OperationDenied")
}

func notFound(code string) bool {
	return strings.HasPrefix(code, "InvalidInstanceId.NotFound") || strings.HasPrefix(code, "ResourceNotFound")
}

// fail maps a non success reply to a typed gRPC error whose text never carries the credential.
func fail(c creds, r reply) error {
	e := errOf(r)
	msg := pluginkit.Truncate(pluginkit.Redact(strings.Join(strings.Fields(e.Message), " "), c.secrets()...), 160)
	switch {
	case authCode(e.Code) || r.code == http.StatusUnauthorized:
		return status.Error(codes.Unauthenticated, "Tencent Cloud rejected the credential")
	case permCode(e.Code) || r.code == http.StatusForbidden:
		return status.Error(codes.PermissionDenied, permissionText(c, e, r.service, r.action))
	case notFound(e.Code):
		return status.Error(codes.NotFound, "not found")
	case throttled(r):
		return status.Error(codes.ResourceExhausted, "Tencent Cloud rate limit reached")
	case r.code >= 500 || strings.HasPrefix(e.Code, "InternalError"):
		return status.Error(codes.Unavailable, fmt.Sprintf("Tencent Cloud answered %d", r.code))
	}
	return status.Error(codes.InvalidArgument, fmt.Sprintf("Tencent Cloud answered %d %s: %s", r.code, pluginkit.Redact(e.Code, c.secrets()...), msg))
}

// decode parses the Response object of a success body, a malformed one is an internal error.
func decode(r reply, into any) error {
	var env struct {
		Response json.RawMessage `json:"Response"`
	}
	if err := json.Unmarshal(r.body, &env); err != nil || len(env.Response) == 0 {
		return status.Error(codes.Internal, "unexpected response from Tencent Cloud")
	}
	if err := json.Unmarshal(env.Response, into); err != nil {
		return status.Error(codes.Internal, "unexpected response from Tencent Cloud")
	}
	return nil
}

// get runs a read, retries throttling, and decodes the success body.
func (cl *client) get(ctx context.Context, c creds, service, region, action string, params, into any) error {
	r, err := cl.call(ctx, c, service, region, action, params, true)
	if err != nil {
		return err
	}
	if !r.ok() {
		return fail(c, r)
	}
	return decode(r, into)
}
