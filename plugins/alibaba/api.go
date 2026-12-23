package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	// defaultBase is empty so every call goes to https://ecs.<region>.aliyuncs.com.
	defaultBase = ""
	userAgent   = "levelrail-plugin-" + pluginName + "/" + pluginVersion
	apiVersion  = "2014-05-26"
	stsVersion  = "2015-04-01"
	stsBaseURL  = "https://sts.aliyuncs.com"
	// stsDurationSeconds is the shortest lifetime AssumeRole allows: the temporary key lives for one call only.
	stsDurationSeconds = "900"
	defaultSession     = "levelrail"
	maxBody            = 4 << 20
	readRetries        = 3
	backoffStart       = 250 * time.Millisecond
	maxBackoff         = 5 * time.Second
	httpTimeout        = 60 * time.Second
	dialTimeout        = 10 * time.Second
	// endpointSuffix is pinned so the SDK never rewrites the host from ALIBABA_CLOUD_ENDPOINT_SUFFIX.
	endpointSuffix = "aliyuncs.com"
)

// regions are the international regions this plugin offers. Each needs its host in plugin.yaml.
var regions = []struct{ id, name string }{
	{"ap-southeast-1", "Singapore"}, {"ap-northeast-1", "Tokyo"}, {"us-east-1", "Virginia"},
	{"eu-central-1", "Frankfurt"}, {"cn-hongkong", "Hong Kong"}, {"us-west-1", "Silicon Valley"},
	{"ap-southeast-5", "Jakarta"},
}

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	instPattern = regexp.MustCompile(`^i-[a-z0-9]{4,40}$`)
	errBadCred  = errors.New("credential must be JSON with access_key_id and access_key_secret")
	rolePattern = regexp.MustCompile(`^acs:ram::[0-9]{1,32}:role/[A-Za-z0-9._@/-]{1,128}$`)
	sessPattern = regexp.MustCompile(`^[A-Za-z0-9.@_=,-]{2,64}$`)
	errBadRole  = errors.New("role_arn must look like acs:ram::<account id>:role/<role name>")
	errBadSess  = errors.New("role_session_name must be 2 to 64 letters, digits or . @ _ = , -")
)

func regionOK(r string) error {
	for _, x := range regions {
		if x.id == r {
			return nil
		}
	}
	return status.Error(codes.InvalidArgument, "region is not one this plugin offers, such as ap-southeast-1")
}

// creds is the per call credential: a JSON object, never stored or logged.
type creds struct {
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
	RegionDefault   string `json:"region_default"`
	// Mode is the credential mode the host picked; sts-role must then carry a role.
	Mode            string `json:"mode"`
	RoleARN         string `json:"role_arn"`
	RoleSessionName string `json:"role_session_name"`
	// sess holds the temporary key of this one call. It is shared by the copies of c inside one RPC and never kept after it.
	sess *session
}

type session struct {
	mu                sync.Mutex
	id, secret, token string
}

func (s *session) values() (string, string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id, s.secret, s.token
}

func parseCreds(raw []byte) (creds, error) {
	var c creds
	if err := json.Unmarshal(raw, &c); err != nil {
		return creds{}, errBadCred
	}
	c.AccessKeyID, c.AccessKeySecret = strings.TrimSpace(c.AccessKeyID), strings.TrimSpace(c.AccessKeySecret)
	c.RegionDefault = strings.TrimSpace(c.RegionDefault)
	if !idPattern.MatchString(c.AccessKeyID) || c.AccessKeySecret == "" || strings.ContainsAny(c.AccessKeySecret, " \t\r\n") {
		return creds{}, errBadCred
	}
	if c.RegionDefault != "" && regionOK(c.RegionDefault) != nil {
		return creds{}, errBadCred
	}
	c.RoleARN, c.RoleSessionName = strings.TrimSpace(c.RoleARN), strings.TrimSpace(c.RoleSessionName)
	if c.Mode == "sts-role" && c.RoleARN == "" {
		return creds{}, errBadRole
	}
	if c.RoleARN != "" {
		if !rolePattern.MatchString(c.RoleARN) {
			return creds{}, errBadRole
		}
		if c.RoleSessionName == "" {
			c.RoleSessionName = defaultSession
		}
		if !sessPattern.MatchString(c.RoleSessionName) {
			return creds{}, errBadSess
		}
		c.sess = &session{}
	}
	return c, nil
}

// secrets lists every value that must never appear in text leaving the plugin.
// It covers the temporary key too, in the encodings an upstream message may echo it in.
func (c creds) secrets() []string {
	raw := []string{c.AccessKeySecret, c.AccessKeyID}
	if c.sess != nil {
		id, sec, tok := c.sess.values()
		raw = append(raw, id, sec, tok)
	}
	out := make([]string, 0, len(raw)*6)
	for _, v := range raw {
		if v == "" {
			continue
		}
		b := []byte(v)
		out = append(out, v, pctEncode(v), url.QueryEscape(v), hex.EncodeToString(b),
			base64.StdEncoding.EncodeToString(b), base64.RawStdEncoding.EncodeToString(b),
			base64.URLEncoding.EncodeToString(b), base64.RawURLEncoding.EncodeToString(b))
	}
	return out
}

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
}

func newClient(base string) *client {
	// Proxy comes from HTTP_PROXY and HTTPS_PROXY only, and a redirect is never followed so a signed call cannot leave its host.
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: dialTimeout}).DialContext,
		TLSHandshakeTimeout: dialTimeout, MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second,
	}
	httpc := &http.Client{Timeout: httpTimeout, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &client{base: strings.TrimRight(base, "/"), httpc: httpc, sleep: sleepCtx}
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

func (cl *client) stsBase() string {
	if cl.base != "" {
		return cl.base
	}
	return stsBaseURL
}

func (cl *client) baseFor(region string) string {
	if cl.base != "" {
		return cl.base
	}
	return "https://ecs." + region + ".aliyuncs.com"
}

// pctEncode is RFC 3986 encoding as the V3 signature requires: space is %20, * is %2A, ~ stays.
func pctEncode(s string) string {
	e := url.QueryEscape(s)
	e = strings.ReplaceAll(e, "+", "%20")
	e = strings.ReplaceAll(e, "*", "%2A")
	return strings.ReplaceAll(e, "%7E", "~")
}

type reply struct {
	code int
	body []byte
}

// signer returns the key pair and token that sign ECS calls: the long term key, or in role mode the
// temporary key assumed once for this call.
func (cl *client) signer(ctx context.Context, c creds) (creds, string, error) {
	if c.sess == nil {
		return c, "", nil
	}
	c.sess.mu.Lock()
	defer c.sess.mu.Unlock()
	if c.sess.token == "" {
		q := url.Values{"RoleArn": {c.RoleARN}, "RoleSessionName": {c.RoleSessionName}, "DurationSeconds": {stsDurationSeconds}}
		var body struct {
			Credentials struct {
				AccessKeyID     string `json:"AccessKeyId"`
				AccessKeySecret string `json:"AccessKeySecret"`
				SecurityToken   string `json:"SecurityToken"`
			} `json:"Credentials"`
		}
		r, err := cl.send(ctx, c, "", cl.stsBase(), stsVersion, "", "AssumeRole", q, true)
		if err != nil {
			return creds{}, "", err
		}
		if !okCode(r.code) {
			// The session lock is held here, so the error is built without it.
			plain := c
			plain.sess = nil
			return creds{}, "", fail(plain, r)
		}
		if err := decode(r, &body); err != nil {
			return creds{}, "", err
		}
		t := body.Credentials
		if t.AccessKeyID == "" || t.AccessKeySecret == "" || t.SecurityToken == "" {
			return creds{}, "", status.Error(codes.Internal, "unexpected response from Alibaba Cloud")
		}
		c.sess.id, c.sess.secret, c.sess.token = t.AccessKeyID, t.AccessKeySecret, t.SecurityToken
	}
	return creds{AccessKeyID: c.sess.id, AccessKeySecret: c.sess.secret}, c.sess.token, nil
}

// call sends one signed ECS request. Only reads (retry true) wait out throttling; a write is never repeated here.
func (cl *client) call(ctx context.Context, c creds, region, action string, q url.Values, retry bool) (reply, error) {
	sc, tok, err := cl.signer(ctx, c)
	if err != nil {
		return reply{}, err
	}
	return cl.send(ctx, sc, tok, cl.baseFor(region), apiVersion, region, action, q, retry)
}

// stsCall sends one STS request signed with the long term key, never the temporary one.
func (cl *client) stsCall(ctx context.Context, c creds, action string) (reply, error) {
	return cl.send(ctx, c, "", cl.stsBase(), stsVersion, "", action, nil, true)
}

// pinned is the one dara.HttpClient the SDK may use. It records the raw reply so status mapping and
// redaction stay ours, refuses any host but the one chosen for the call, and never follows redirects.
type pinned struct {
	ctx   context.Context
	host  string
	httpc *http.Client
	got   *reply
}

func (p *pinned) Call(req *http.Request, _ *http.Transport) (*http.Response, error) {
	if req.URL.Host != p.host {
		return nil, errors.New("host is not the pinned endpoint")
	}
	resp, err := p.httpc.Do(req.WithContext(p.ctx))
	if err != nil {
		return nil, err
	}
	data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	_ = resp.Body.Close()
	if rerr != nil {
		return nil, rerr
	}
	p.got = &reply{code: resp.StatusCode, body: data}
	resp.Body = io.NopCloser(strings.NewReader(string(data)))
	return resp, nil
}

// once makes exactly one SDK call: retries are off in the SDK so a repeat is only ever our own read loop.
func (cl *client) once(ctx context.Context, c creds, token, base, version, action string, q url.Values) (reply, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return reply{}, status.Error(codes.Internal, "could not build the request")
	}
	p := &pinned{ctx: ctx, host: u.Host, httpc: cl.httpc}
	cfg := &openapi.Config{
		AccessKeyId: dara.String(c.AccessKeyID), AccessKeySecret: dara.String(c.AccessKeySecret),
		Endpoint: dara.String(u.Host), Protocol: dara.String(u.Scheme), EndpointSuffix: dara.String(endpointSuffix),
		UserAgent: dara.String(userAgent), DisableSdkUserAgentInsights: dara.Bool(true),
		HttpClient: p, RetryOptions: &dara.RetryOptions{Retryable: false},
	}
	if token != "" {
		cfg.SecurityToken = dara.String(token)
	}
	sdk, err := openapi.NewClient(cfg)
	if err != nil {
		return reply{}, status.Error(codes.Internal, "could not build the request")
	}
	query := make(map[string]*string, len(q))
	for k, v := range q {
		if len(v) > 0 {
			query[k] = dara.String(v[0])
		}
	}
	params := &openapi.Params{
		Action: dara.String(action), Version: dara.String(version), Protocol: dara.String(u.Scheme), Method: dara.String(http.MethodPost),
		AuthType: dara.String("AK"), Style: dara.String("RPC"), Pathname: dara.String("/"), ReqBodyType: dara.String("json"), BodyType: dara.String("json"),
	}
	// The SDK parsed result and error are dropped on purpose: the raw reply decides, and its text is redacted by fail.
	_, _ = sdk.CallApi(params, &openapi.OpenApiRequest{Query: query}, &dara.RuntimeOptions{})
	if p.got != nil {
		return *p.got, nil
	}
	if ctx.Err() != nil {
		return reply{}, status.FromContextError(ctx.Err()).Err()
	}
	return reply{}, status.Error(codes.Unavailable, "Alibaba Cloud could not be reached")
}

func (cl *client) send(ctx context.Context, c creds, token, base, version, region, action string, q url.Values, retry bool) (reply, error) {
	if q == nil {
		q = url.Values{}
	}
	if region != "" {
		q.Set("RegionId", region)
	}
	delay := backoffStart
	for attempt := 0; ; attempt++ {
		r, err := cl.once(ctx, c, token, base, version, action, q)
		if err != nil {
			return reply{}, err
		}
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

type apiErr struct {
	Code    string `json:"Code"`
	Message string `json:"Message"`
}

func errOf(r reply) apiErr {
	var e apiErr
	_ = json.Unmarshal(r.body, &e)
	return e
}

func throttled(r reply) bool {
	return r.code == http.StatusTooManyRequests || strings.HasPrefix(errOf(r).Code, "Throttling")
}

func authCode(code string) bool {
	return strings.HasPrefix(code, "InvalidAccessKeyId") || strings.HasPrefix(code, "SignatureDoesNotMatch") ||
		strings.HasPrefix(code, "IncompleteSignature") || strings.HasPrefix(code, "InvalidSecurityToken") ||
		code == "Forbidden.AccessKeyDisabled" || code == "MissingAuthorization"
}

// fail maps a non success reply to a typed gRPC error whose text never carries the credential.
// Alibaba reports most errors as 400 or 404 with a Code, so the Code decides.
func fail(c creds, r reply) error {
	e := errOf(r)
	msg := pluginkit.Truncate(pluginkit.Redact(strings.Join(strings.Fields(e.Message), " "), c.secrets()...), 160)
	switch {
	case authCode(e.Code) || r.code == http.StatusUnauthorized:
		return status.Error(codes.Unauthenticated, "Alibaba Cloud rejected the credential")
	case permissionCode(e.Code) || r.code == http.StatusForbidden:
		return status.Error(codes.PermissionDenied, permissionText(c, e))
	case notFound(e.Code):
		return status.Error(codes.NotFound, "not found")
	case throttled(r):
		return status.Error(codes.ResourceExhausted, "Alibaba Cloud rate limit reached")
	case r.code >= 500:
		return status.Error(codes.Unavailable, fmt.Sprintf("Alibaba Cloud answered %d", r.code))
	}
	return status.Error(codes.InvalidArgument, fmt.Sprintf("Alibaba Cloud answered %d %s: %s", r.code, pluginkit.Redact(e.Code, c.secrets()...), msg))
}

func notFound(code string) bool { return strings.HasSuffix(code, ".NotFound") && !authCode(code) }

// decode parses a success body, a malformed one is an internal error.
func decode(r reply, into any) error {
	if err := json.Unmarshal(r.body, into); err != nil {
		return status.Error(codes.Internal, "unexpected response from Alibaba Cloud")
	}
	return nil
}

func okCode(code int) bool { return code >= 200 && code < 300 }

// get runs a read, retries throttling, and decodes the success body.
func (cl *client) get(ctx context.Context, c creds, region, action string, q url.Values, into any) error {
	r, err := cl.call(ctx, c, region, action, q, true)
	if err != nil {
		return err
	}
	if !okCode(r.code) {
		return fail(c, r)
	}
	return decode(r, into)
}
