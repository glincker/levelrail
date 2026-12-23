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
	"time"

	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/dara"

	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const (
	pluginName = "alidns"
	// defaultBase is empty so calls go to the pinned hosts below.
	defaultBase = ""
	dnsHost     = "alidns.aliyuncs.com"
	stsHost     = "sts.aliyuncs.com"
	userAgent   = "levelrail-plugin-" + pluginName + "/" + pluginVersion
	dnsVersion  = "2015-01-09"
	stsVersion  = "2015-04-01"
	// stsDurationSeconds is the shortest AssumeRole lifetime: the temporary key lives for one operation.
	stsDurationSeconds = "900"
	defaultSession     = "levelrail"
	maxBody            = 4 << 20
	readRetries        = 3
	backoffStart       = 250 * time.Millisecond
	maxBackoff         = 5 * time.Second
	httpTimeout        = 30 * time.Second
	dialTimeout        = 10 * time.Second
	// endpointSuffix is pinned so the SDK never rewrites the host from ALIBABA_CLOUD_ENDPOINT_SUFFIX.
	endpointSuffix = "aliyuncs.com"
)

var (
	idPattern   = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)
	rolePattern = regexp.MustCompile(`^acs:ram::[0-9]{1,32}:role/[A-Za-z0-9._@/-]{1,128}$`)
	sessPattern = regexp.MustCompile(`^[A-Za-z0-9.@_=,-]{2,64}$`)
	errBadCred  = errors.New("the credential must be JSON with access_key_id and access_key_secret")
	errBadRole  = errors.New("role_arn must look like acs:ram::<account id>:role/<role name>")
	errBadSess  = errors.New("role_session_name must be 2 to 64 letters, digits or . @ _ = , -")
)

// apiError is a typed failure whose text never carries the credential.
type apiError struct {
	detail    string
	retryable bool
}

func (e *apiError) Error() string { return e.detail }

// creds is the per call credential: a JSON object, never stored or logged.
type creds struct {
	AccessKeyID     string `json:"access_key_id"`
	AccessKeySecret string `json:"access_key_secret"`
	RoleARN         string `json:"role_arn"`
	RoleSessionName string `json:"role_session_name"`
	// tmp is the temporary key of this one operation, kept only to redact it.
	tmp [3]string
}

func parseCreds(raw string) (*creds, error) {
	var c creds
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return nil, errBadCred
	}
	c.AccessKeyID, c.AccessKeySecret = strings.TrimSpace(c.AccessKeyID), strings.TrimSpace(c.AccessKeySecret)
	if !idPattern.MatchString(c.AccessKeyID) || c.AccessKeySecret == "" || strings.ContainsAny(c.AccessKeySecret, " \t\r\n") {
		return nil, errBadCred
	}
	c.RoleARN, c.RoleSessionName = strings.TrimSpace(c.RoleARN), strings.TrimSpace(c.RoleSessionName)
	if c.RoleARN != "" {
		if !rolePattern.MatchString(c.RoleARN) {
			return nil, errBadRole
		}
		if c.RoleSessionName == "" {
			c.RoleSessionName = defaultSession
		}
		if !sessPattern.MatchString(c.RoleSessionName) {
			return nil, errBadSess
		}
	}
	return &c, nil
}

// pctEncode is RFC 3986 encoding as the V3 signature requires.
func pctEncode(s string) string {
	e := url.QueryEscape(s)
	e = strings.ReplaceAll(e, "+", "%20")
	e = strings.ReplaceAll(e, "*", "%2A")
	return strings.ReplaceAll(e, "%7E", "~")
}

// secrets lists every value that must never leave the plugin, in the encodings an upstream message may echo.
func (c *creds) secrets() []string {
	raw := append([]string{c.AccessKeySecret, c.AccessKeyID}, c.tmp[:]...)
	out := make([]string, 0, len(raw)*8)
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

type reply struct {
	code int
	body []byte
}

type client struct {
	base  string
	httpc *http.Client
	sleep func(context.Context, time.Duration) error
}

func newClient(base string) *client {
	// Proxy comes from the environment only, and a redirect is never followed so a signed call cannot leave its host.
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

func (cl *client) baseFor(host string) string {
	if cl.base != "" {
		return cl.base
	}
	return "https://" + host
}

// pinned is the one dara.HttpClient the SDK may use. It records the raw reply so status mapping and
// redaction stay ours, refuses any host but the chosen one, and never follows redirects.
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

// once makes exactly one SDK call: SDK retries are off so a repeat is only ever our own read loop.
func (cl *client) once(ctx context.Context, id, secret, token, host, version, action string, q url.Values) (reply, error) {
	u, err := url.Parse(cl.baseFor(host))
	if err != nil || u.Host == "" {
		return reply{}, &apiError{detail: "could not build the request"}
	}
	p := &pinned{ctx: ctx, host: u.Host, httpc: cl.httpc}
	cfg := &openapi.Config{
		AccessKeyId: dara.String(id), AccessKeySecret: dara.String(secret),
		Endpoint: dara.String(u.Host), Protocol: dara.String(u.Scheme), EndpointSuffix: dara.String(endpointSuffix),
		UserAgent: dara.String(userAgent), DisableSdkUserAgentInsights: dara.Bool(true),
		HttpClient: p, RetryOptions: &dara.RetryOptions{Retryable: false},
	}
	if token != "" {
		cfg.SecurityToken = dara.String(token)
	}
	sdk, err := openapi.NewClient(cfg)
	if err != nil {
		return reply{}, &apiError{detail: "could not build the request"}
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
	// The SDK parsed result and error are dropped on purpose: the raw reply decides and its text is redacted by failReply.
	_, _ = sdk.CallApi(params, &openapi.OpenApiRequest{Query: query}, &dara.RuntimeOptions{})
	if p.got != nil {
		return *p.got, nil
	}
	if ctx.Err() != nil {
		return reply{}, &apiError{detail: "the request was cancelled", retryable: true}
	}
	return reply{}, &apiError{detail: "Alibaba Cloud could not be reached", retryable: true}
}

// send performs a call. Only reads (retry true) wait out throttling; a write is never repeated.
func (cl *client) send(ctx context.Context, id, secret, token, host, version, action string, q url.Values, retry bool) (reply, error) {
	delay := backoffStart
	for attempt := 0; ; attempt++ {
		r, err := cl.once(ctx, id, secret, token, host, version, action, q)
		if err != nil {
			return reply{}, err
		}
		if throttled(r) && retry && attempt < readRetries {
			if err := cl.sleep(ctx, delay); err != nil {
				return reply{}, &apiError{detail: "the request was cancelled", retryable: true}
			}
			delay = min(delay*2, maxBackoff)
			continue
		}
		return r, nil
	}
}

// assume trades the long term key for a one operation temporary key when a role is set.
func (cl *client) assume(ctx context.Context, c *creds) error {
	if c.RoleARN == "" || c.tmp[2] != "" {
		return nil
	}
	q := url.Values{"RoleArn": {c.RoleARN}, "RoleSessionName": {c.RoleSessionName}, "DurationSeconds": {stsDurationSeconds}}
	r, err := cl.send(ctx, c.AccessKeyID, c.AccessKeySecret, "", stsHost, stsVersion, "AssumeRole", q, true)
	if err != nil {
		return err
	}
	if !okCode(r.code) {
		return failReply(c, r)
	}
	var body struct {
		Credentials struct {
			AccessKeyID     string `json:"AccessKeyId"`
			AccessKeySecret string `json:"AccessKeySecret"`
			SecurityToken   string `json:"SecurityToken"`
		} `json:"Credentials"`
	}
	if err := json.Unmarshal(r.body, &body); err != nil {
		return &apiError{detail: "unexpected response from Alibaba Cloud"}
	}
	t := body.Credentials
	if t.AccessKeyID == "" || t.AccessKeySecret == "" || t.SecurityToken == "" {
		return &apiError{detail: "unexpected response from Alibaba Cloud"}
	}
	c.tmp = [3]string{t.AccessKeyID, t.AccessKeySecret, t.SecurityToken}
	return nil
}

// dnsCall sends one signed Alidns request, with the temporary key in role mode.
func (cl *client) dnsCall(ctx context.Context, c *creds, action string, q url.Values, retry bool) (reply, error) {
	id, secret, token := c.AccessKeyID, c.AccessKeySecret, ""
	if c.RoleARN != "" {
		if err := cl.assume(ctx, c); err != nil {
			return reply{}, err
		}
		id, secret, token = c.tmp[0], c.tmp[1], c.tmp[2]
	}
	return cl.send(ctx, id, secret, token, dnsHost, dnsVersion, action, q, retry)
}

// callerType asks STS who owns the long term key.
func (cl *client) callerType(ctx context.Context, c *creds) (string, error) {
	r, err := cl.send(ctx, c.AccessKeyID, c.AccessKeySecret, "", stsHost, stsVersion, "GetCallerIdentity", nil, true)
	if err != nil {
		return "", err
	}
	if !okCode(r.code) {
		return "", failReply(c, r)
	}
	var id struct {
		IdentityType string `json:"IdentityType"`
	}
	if err := json.Unmarshal(r.body, &id); err != nil {
		return "", &apiError{detail: "unexpected response from Alibaba Cloud"}
	}
	return id.IdentityType, nil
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

func okCode(code int) bool { return code >= 200 && code < 300 }

func throttled(r reply) bool {
	return r.code == http.StatusTooManyRequests || strings.HasPrefix(errOf(r).Code, "Throttling")
}

func authCode(code string) bool {
	return strings.HasPrefix(code, "InvalidAccessKeyId") || strings.HasPrefix(code, "SignatureDoesNotMatch") ||
		strings.HasPrefix(code, "IncompleteSignature") || strings.HasPrefix(code, "InvalidSecurityToken") ||
		code == "Forbidden.AccessKeyDisabled" || code == "MissingAuthorization"
}

func isDuplicate(r reply) bool { return errOf(r).Code == "DomainRecordDuplicate" }

func zoneMissing(r reply) bool {
	c := errOf(r).Code
	return strings.HasPrefix(c, "InvalidDomainName.NoExist") || c == "DomainNotExists" || strings.HasPrefix(c, "InvalidDomainName.NotFound")
}

// recordGone reports a delete of a record that is already absent.
func recordGone(r reply) bool {
	c := errOf(r).Code
	return strings.HasPrefix(c, "DomainRecordNotBelongToUser") || strings.Contains(c, "NotExist") || strings.Contains(c, "NoExist") || strings.Contains(c, "NotFound")
}

// fail maps a non success reply to a typed error whose text never carries the credential.
func failReply(c *creds, r reply) error {
	e := errOf(r)
	msg := pluginkit.Truncate(pluginkit.Redact(strings.Join(strings.Fields(e.Message), " "), c.secrets()...), 160)
	switch {
	case authCode(e.Code) || r.code == http.StatusUnauthorized:
		return &apiError{detail: "authentication failed: Alibaba Cloud rejected the access key"}
	case strings.HasPrefix(e.Code, "Forbidden") || strings.HasPrefix(e.Code, "NoPermission") || r.code == http.StatusForbidden:
		return &apiError{detail: "the RAM user lacks the Alidns permission this call needs"}
	case throttled(r):
		return &apiError{detail: "rate limited by Alibaba Cloud DNS", retryable: true}
	case r.code >= 500:
		return &apiError{detail: fmt.Sprintf("Alibaba Cloud DNS service error (HTTP %d)", r.code), retryable: true}
	}
	code := pluginkit.Redact(e.Code, c.secrets()...)
	return &apiError{detail: fmt.Sprintf("Alibaba Cloud DNS rejected the request (HTTP %d) %s: %s", r.code, code, msg)}
}
