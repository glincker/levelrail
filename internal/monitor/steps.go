package monitor

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// KindAPI runs several HTTP requests in order and can keep values from one for the next.
const KindAPI = "api"

// Failure classes only api monitors report, always prefixed with the failing step.
const (
	ReasonJSON     = "json"
	ReasonCapture  = "capture"
	ReasonTooLarge = "response_too_large"
)

// Capture sources.
const (
	CaptureJSON   = "json"
	CaptureHeader = "header"
	CaptureCookie = "cookie"
)

// Step is one request of an api monitor. Header values and the body are secrets kept outside it.
type Step struct {
	Name        string        `json:"name"`
	Method      string        `json:"method,omitempty"`
	URL         string        `json:"url"`
	HeaderNames []string      `json:"header_names,omitempty"`
	HasBody     bool          `json:"has_body,omitempty"`
	Expect      []StatusRange `json:"expect,omitempty"`
	Contains    string        `json:"contains,omitempty"`
	JSON        []JSONCheck   `json:"json,omitempty"`
	Capture     []Capture     `json:"capture,omitempty"`
}

// JSONCheck requires a dot path in the response to exist, and to equal Equals when it is set.
type JSONCheck struct {
	Path   string  `json:"path"`
	Equals *string `json:"equals,omitempty"`
}

// Capture keeps one value of a response, in memory for that run only, as {{name}} for later steps.
type Capture struct {
	Name string `json:"name"`
	From string `json:"from"`
	Key  string `json:"key"`
}

// StepValues are the write only parts of one step. On update nil keeps what the step of the same name has.
type StepValues struct {
	Headers map[string]string
	Body    *string
}

var (
	stepNameRe = regexp.MustCompile(`^[A-Za-z0-9 ._-]{1,40}$`)
	varNameRe  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,31}$`)
	varRefRe   = regexp.MustCompile(`\{\{([A-Za-z_][A-Za-z0-9_]{0,31})\}\}`)
)

func stepHeaderKey(step, header string) string { return "step:" + step + ":hdr:" + header }
func stepBodyKey(step string) string           { return "step:" + step + ":body" }

// secretNames lists what a monitor keeps in the secrets store.
func secretNames(m Monitor) []string {
	// ref: 85443fd15c20
	if m.Kind != KindAPI {
		return m.Spec.HeaderNames
	}
	var out []string
	for _, st := range m.Spec.Steps {
		for _, h := range st.HeaderNames {
			out = append(out, stepHeaderKey(st.Name, h))
		}
		if st.HasBody {
			out = append(out, stepBodyKey(st.Name))
		}
	}
	return out
}

// storeKey is the secrets store key of a name from secretNames; header names cannot contain a colon.
func storeKey(name string) string {
	if strings.HasPrefix(name, "step:") {
		return name
	}
	return headerKey(name)
}

// placeholderURL fills every reference with a stand-in so the template can be parsed and guarded.
func placeholderURL(raw string) string { return varRefRe.ReplaceAllString(raw, "x") }

// literalOrigin reports that no kept value can choose the scheme, host or port.
func literalOrigin(raw string) bool {
	_, rest, ok := strings.Cut(raw, "://")
	if !ok {
		return false
	}
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		rest = rest[:i]
	}
	scheme := raw[:len(raw)-len(rest)]
	return !strings.ContainsAny(rest, "{}") && !strings.ContainsAny(scheme[:strings.Index(scheme, "://")], "{}")
}

// unknownRef returns the first reference in s that known does not hold.
func unknownRef(s string, known map[string]bool) (string, bool) {
	for _, m := range varRefRe.FindAllStringSubmatch(s, -1) {
		if !known[m[1]] {
			return m[1], true
		}
	}
	return "", false
}

func validateSteps(s Spec, cfg Config, bad func(string, ...any) error) error {
	limit := cfg.MaxSteps
	if limit <= 0 {
		limit = DefaultMaxSteps
	}
	if len(s.Steps) == 0 || len(s.Steps) > limit {
		return bad("an api monitor needs 1 to %d steps (APP_MONITOR_API_MAX_STEPS)", limit)
	}
	names, known := map[string]bool{}, map[string]bool{}
	for i, st := range s.Steps {
		n := i + 1
		if !stepNameRe.MatchString(st.Name) || names[st.Name] {
			return bad("step %d needs a unique name of 1 to 40 letters, digits, space, dot, dash or underscore", n)
		}
		names[st.Name] = true
		u, err := url.Parse(placeholderURL(st.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return bad("step %d: url must be an absolute http or https URL", n)
		}
		if u.User != nil {
			return bad("step %d: url must not embed credentials, use a header", n)
		}
		if !literalOrigin(st.URL) {
			return bad("step %d: the scheme, host and port cannot use a kept value", n)
		}
		if ref, ok := unknownRef(st.URL, known); ok {
			return bad("step %d: {{%s}} is not kept by an earlier step", n, ref)
		}
		switch st.Method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			return bad("step %d: method must be GET, HEAD, POST, PUT, PATCH or DELETE", n)
		}
		if len(st.HeaderNames) > cfg.MaxHeaders || len(st.JSON) > cfg.MaxHeaders || len(st.Capture) > cfg.MaxHeaders {
			return bad("step %d: at most %d headers, json checks and kept values each (APP_MONITOR_HEADER_MAX_COUNT)", n, cfg.MaxHeaders)
		}
		for _, h := range st.HeaderNames {
			if !headerNameRe.MatchString(h) {
				return bad("step %d: header name %q is not valid", n, h)
			}
		}
		for _, r := range st.Expect {
			if r.Min < 100 || r.Max > 599 || r.Min > r.Max {
				return bad("step %d: expected status ranges must sit within 100 to 599", n)
			}
		}
		if len(st.Contains) > cfg.BodyMaxBytes {
			return bad("step %d: contains is longer than the body limit (APP_MONITOR_BODY_MAX_BYTES)", n)
		}
		for _, c := range st.JSON {
			if c.Path == "" || len(c.Path) > 200 || c.Equals != nil && len(*c.Equals) > cfg.HeaderMaxBytes {
				return bad("step %d: a json check needs a path of at most 200 characters and a short value", n)
			}
			if c.Equals != nil {
				if ref, ok := unknownRef(*c.Equals, known); ok {
					return bad("step %d: {{%s}} is not kept by an earlier step", n, ref)
				}
			}
		}
		if st.Method == http.MethodHead && (st.Contains != "" || len(st.JSON) > 0) {
			return bad("step %d: body checks need a method that returns a body", n)
		}
		for _, c := range st.Capture {
			if !varNameRe.MatchString(c.Name) || c.Key == "" || len(c.Key) > 200 {
				return bad("step %d: a kept value needs a name (letters, digits, underscore) and a key", n)
			}
			if c.From != CaptureJSON && c.From != CaptureHeader && c.From != CaptureCookie {
				return bad("step %d: keep from json, header or cookie", n)
			}
			known[c.Name] = true
		}
	}
	return nil
}

// checkStepRefs checks the references inside header values and bodies, which the definition does not hold.
func checkStepRefs(steps []Step, values map[string]string) error {
	known := map[string]bool{}
	for i, st := range steps {
		for _, h := range st.HeaderNames {
			if ref, ok := unknownRef(values[stepHeaderKey(st.Name, h)], known); ok {
				return errInvalidf("step %d header %s: {{%s}} is not kept by an earlier step", i+1, h, ref)
			}
		}
		if ref, ok := unknownRef(values[stepBodyKey(st.Name)], known); st.HasBody && ok {
			return errInvalidf("step %d body: {{%s}} is not kept by an earlier step", i+1, ref)
		}
		for _, c := range st.Capture {
			known[c.Name] = true
		}
	}
	return nil
}

// expand fills references with kept values, failing on an unknown one or a result over limit.
func expand(tpl string, kept map[string]string, escape func(string) string, limit int) (string, bool) {
	var b strings.Builder
	last := 0
	for _, m := range varRefRe.FindAllStringSubmatchIndex(tpl, -1) {
		v, ok := kept[tpl[m[2]:m[3]]]
		if !ok {
			return "", false
		}
		if escape != nil {
			v = escape(v)
		}
		b.WriteString(tpl[last:m[0]])
		b.WriteString(v)
		last = m[1]
		if b.Len() > limit {
			return "", false
		}
	}
	b.WriteString(tpl[last:])
	return b.String(), b.Len() <= limit || last == 0
}

func expandURL(tpl string, kept map[string]string, limit int) (string, bool) {
	path, query, hasQuery := strings.Cut(tpl, "?")
	out, ok := expand(path, kept, url.PathEscape, limit)
	if !ok || !hasQuery {
		return out, ok
	}
	q, ok := expand(query, kept, url.QueryEscape, limit)
	return out + "?" + q, ok
}

func jsonEscape(v string) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b[1 : len(b)-1])
}

func bodyEscape(contentType string) func(string) string {
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "json"):
		return jsonEscape
	case strings.Contains(ct, "x-www-form-urlencoded"):
		return url.QueryEscape
	}
	return nil
}

// checkAPI runs the steps in order and names the first one that fails.
func (c *Checker) checkAPI(ctx context.Context, m Monitor, values map[string]string, res *Result) {
	kept := map[string]string{}
	for i, st := range m.Spec.Steps {
		code, reason := c.runStep(ctx, m.Timeout, st, values, kept)
		res.Code = code
		if reason != "" {
			res.Reason = fmt.Sprintf("step %d %s: %s", i+1, st.Name, reason)
			return
		}
	}
	res.OK = len(m.Spec.Steps) > 0
}

// runStep returns the status code and a failure class. No error text leaves it: it can quote kept values.
// timeout covers this step's request and body.
func (c *Checker) runStep(ctx context.Context, timeout time.Duration, st Step, values, kept map[string]string) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, reason := c.stepRequest(ctx, st, values, kept)
	if reason != "" {
		return 0, reason
	}
	// Redirects are never followed, so headers and bodies stay on the origin they were entered for.
	resp, err := c.noFollow.Do(req)
	if err != nil {
		return 0, classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	code := resp.StatusCode
	if !statusExpected(st.Expect, code) {
		return code, ReasonStatus
	}
	needJSON := len(st.JSON) > 0
	for _, cp := range st.Capture {
		needJSON = needJSON || cp.From == CaptureJSON
	}
	var body []byte
	if needJSON || st.Contains != "" {
		if body, err = io.ReadAll(io.LimitReader(resp.Body, int64(c.cfg.BodyMaxBytes)+1)); err != nil {
			return code, classify(err)
		}
	}
	truncated := len(body) > c.cfg.BodyMaxBytes
	if truncated {
		body = body[:c.cfg.BodyMaxBytes]
	}
	if st.Contains != "" && !bytes.Contains(body, []byte(st.Contains)) {
		return code, ReasonKeyword
	}
	var doc any
	if needJSON {
		if truncated {
			return code, ReasonTooLarge
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if dec.Decode(&doc) != nil {
			return code, ReasonJSON
		}
	}
	for _, ck := range st.JSON {
		got, ok := jsonValue(doc, ck.Path)
		if !ok {
			return code, ReasonJSON
		}
		if ck.Equals == nil {
			continue
		}
		want, ok := expand(*ck.Equals, kept, nil, c.cfg.BodyMaxBytes)
		if !ok || !jsonEquals(got, want) {
			return code, ReasonJSON
		}
	}
	for _, cp := range st.Capture {
		v, ok := captured(resp, doc, cp)
		if !ok || len(v) > c.cfg.HeaderMaxBytes {
			return code, ReasonCapture
		}
		kept[cp.Name] = v
	}
	return code, ""
}

func (c *Checker) stepRequest(ctx context.Context, st Step, values, kept map[string]string) (*http.Request, string) {
	limit := c.cfg.BodyMaxBytes
	target, ok := expandURL(st.URL, kept, limit)
	if !ok || !sameOrigin(target, placeholderURL(st.URL)) {
		return nil, ReasonBadRequest
	}
	headers := http.Header{}
	headers.Set("User-Agent", c.cfg.UserAgent)
	for _, name := range st.HeaderNames {
		raw, found := values[stepHeaderKey(st.Name, name)]
		if !found {
			return nil, ReasonSecretMissing
		}
		v, ok := expand(raw, kept, nil, limit)
		if !ok || strings.ContainsAny(v, "\r\n\x00") {
			return nil, ReasonBadRequest
		}
		headers.Set(name, v)
	}
	var body io.Reader
	if st.HasBody {
		raw, found := values[stepBodyKey(st.Name)]
		if !found {
			return nil, ReasonSecretMissing
		}
		if headers.Get("Content-Type") == "" && json.Valid([]byte(raw)) {
			headers.Set("Content-Type", "application/json")
		}
		v, ok := expand(raw, kept, bodyEscape(headers.Get("Content-Type")), limit)
		if !ok {
			return nil, ReasonBadRequest
		}
		body = strings.NewReader(v)
	}
	req, err := http.NewRequestWithContext(ctx, st.Method, target, body)
	if err != nil {
		return nil, ReasonBadRequest
	}
	req.Header = headers
	return req, ""
}

// jsonValue walks a dot path; a number segment indexes an array.
func jsonValue(doc any, path string) (any, bool) {
	cur := doc
	for _, seg := range strings.Split(path, ".") {
		switch v := cur.(type) {
		case map[string]any:
			next, ok := v[seg]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			i, err := strconv.Atoi(seg)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			cur = v[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

// jsonEquals compares a decoded scalar or null with its expected text.
func jsonEquals(got any, want string) bool {
	if got == nil {
		return want == "null"
	}
	s, scalar := jsonScalar(got)
	return scalar && s == want
}

func jsonScalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	case bool:
		return strconv.FormatBool(x), true
	}
	return "", false
}

func captured(resp *http.Response, doc any, cp Capture) (string, bool) {
	switch cp.From {
	case CaptureHeader:
		v := resp.Header.Get(cp.Key)
		return v, v != ""
	case CaptureCookie:
		for _, ck := range resp.Cookies() {
			if ck.Name == cp.Key {
				return ck.Value, true
			}
		}
		return "", false
	}
	v, ok := jsonValue(doc, cp.Key)
	if !ok {
		return "", false
	}
	return jsonScalar(v)
}

// stepValues merges the sent header values and bodies with the ones kept from cur, and records their
// names on steps. A kept value only goes to a step of the same name on the same origin.
func (s *Service) stepValues(ctx context.Context, steps []Step, in []StepValues, cur Monitor) (map[string]string, error) {
	out := map[string]string{}
	keptAny := false
	keep := func(key string) error {
		if s.secrets == nil {
			return errInvalidf("the secrets store is not available")
		}
		v, err := s.secrets.Resolve(ctx, secretService(cur.ID), key)
		if err != nil {
			return errInvalidf("a stored value cannot be read, send the step headers and body again")
		}
		out[key], keptAny = v, true
		return nil
	}
	maxBody := s.cfg.StepBodyMaxBytes
	if maxBody <= 0 {
		maxBody = DefaultStepBodyMaxBytes
	}
	for i := range steps {
		st := &steps[i]
		var sent StepValues
		if i < len(in) {
			sent = in[i]
		}
		var old *Step
		for j := range cur.Spec.Steps {
			if cur.Spec.Steps[j].Name == st.Name {
				old = &cur.Spec.Steps[j]
			}
		}
		st.HeaderNames, st.HasBody = nil, false
		keepsOld := old != nil && (sent.Headers == nil && len(old.HeaderNames) > 0 || sent.Body == nil && old.HasBody)
		if keepsOld && !sameOrigin(placeholderURL(old.URL), placeholderURL(st.URL)) {
			return nil, errInvalidf("step %d points at another origin, send its headers and body again or clear them", i+1)
		}
		if sent.Headers != nil {
			headers, names, err := s.canonicalHeaders(sent.Headers)
			if err != nil {
				return nil, err
			}
			st.HeaderNames = names
			for name, v := range headers {
				out[stepHeaderKey(st.Name, name)] = v
			}
		} else if old != nil {
			st.HeaderNames = old.HeaderNames
			for _, name := range old.HeaderNames {
				if err := keep(stepHeaderKey(st.Name, name)); err != nil {
					return nil, err
				}
			}
		}
		if sent.Body != nil && *sent.Body != "" {
			if len(*sent.Body) > maxBody {
				return nil, errInvalidf("step %d body is over %d bytes (APP_MONITOR_API_BODY_MAX_BYTES)", i+1, maxBody)
			}
			if s.secrets == nil {
				return nil, errInvalidf("the secrets store is not available, a body cannot be stored")
			}
			st.HasBody, out[stepBodyKey(st.Name)] = true, *sent.Body
		} else if sent.Body == nil && old != nil && old.HasBody {
			st.HasBody = true
			if err := keep(stepBodyKey(st.Name)); err != nil {
				return nil, err
			}
		}
	}
	// A kept login can yield a token, so no step may reach an origin the monitor did not already call.
	if keptAny {
		for i, st := range steps {
			known := false
			for _, o := range cur.Spec.Steps {
				known = known || sameOrigin(placeholderURL(o.URL), placeholderURL(st.URL))
			}
			if !known {
				return nil, errInvalidf("step %d adds a new origin, send every step's headers and body again", i+1)
			}
		}
	}
	return out, nil
}
