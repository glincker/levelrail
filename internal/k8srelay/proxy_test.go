package k8srelay

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResp(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func newTestHandler(t *testing.T, cfg Config, lim Limits, rt http.RoundTripper) *Handler {
	t.Helper()
	p, err := NewPolicy(cfg, lim)
	if err != nil {
		t.Fatal(err)
	}
	h, err := NewHandler(p, rt, func() (string, error) { return "sa-token", nil }, "https://kubernetes.default.svc")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(h http.Handler, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestHandlerForwardsAndFilters(t *testing.T) {
	var seen *http.Request
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, DefaultLimits(), rtFunc(func(r *http.Request) (*http.Response, error) {
		seen = r
		return jsonResp(200, `{"kind":"Secret","data":{"k":"c2VjcmV0"},"metadata":{"name":"s"}}`), nil
	}))
	w := do(h, "GET", "/api/v1/namespaces/apps/secrets/s", "", "Authorization", "Bearer caller", "Cookie", "x=y")
	if w.Code != 200 || strings.Contains(w.Body.String(), "c2VjcmV0") {
		t.Fatalf("code %d body %s", w.Code, w.Body)
	}
	if seen.Header.Get("Authorization") != "Bearer sa-token" || seen.Header.Get("Cookie") != "" {
		t.Fatalf("headers not rebuilt: %v", seen.Header)
	}
	if seen.URL.String() != "https://kubernetes.default.svc/api/v1/namespaces/apps/secrets/s" {
		t.Fatalf("url %s", seen.URL)
	}
}

func TestHandlerDeniesWithoutUpstreamCall(t *testing.T) {
	calls := 0
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, DefaultLimits(), rtFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return jsonResp(200, `{}`), nil
	}))
	w := do(h, "POST", "/api/v1/namespaces/apps/pods/x/exec", "")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "relay_denied:subresource") || calls != 0 {
		t.Fatalf("code %d calls %d body %s", w.Code, calls, w.Body)
	}
}

func TestHandlerWriteValidation(t *testing.T) {
	var got string
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}, Writes: true}, DefaultLimits(), rtFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		got = r.URL.RawQuery + "|" + string(b)
		return jsonResp(201, `{"kind":"Deployment"}`), nil
	}))
	good := `{"metadata":{"name":"w"},"spec":{"template":{"spec":{"automountServiceAccountToken":false,"containers":[{"name":"a","image":"nginx","securityContext":{"runAsNonRoot":true,"allowPrivilegeEscalation":false}}]}}}}`
	w := do(h, "POST", "/apis/apps/v1/namespaces/apps/deployments", good, "Content-Type", "application/json")
	if w.Code != 201 || !strings.HasPrefix(got, "fieldManager=levelrail|") {
		t.Fatalf("code %d got %q", w.Code, got)
	}
	priv := strings.Replace(good, `"image":"nginx"`, `"image":"nginx","securityContext":{"privileged":true,"runAsNonRoot":true,"allowPrivilegeEscalation":false}`, 1)
	if w := do(h, "POST", "/apis/apps/v1/namespaces/apps/deployments", priv, "Content-Type", "application/json"); w.Code != 403 {
		t.Fatalf("privileged accepted: %d", w.Code)
	}
	big := DefaultLimits()
	big.MaxRequestBytes = 16
	h2 := newTestHandler(t, Config{Namespaces: []string{"apps"}, Writes: true}, big, rtFunc(func(*http.Request) (*http.Response, error) { return jsonResp(200, `{}`), nil }))
	if w := do(h2, "POST", "/apis/apps/v1/namespaces/apps/deployments", good, "Content-Type", "application/json"); w.Code != 413 {
		t.Fatalf("oversize body: %d", w.Code)
	}
}

func TestHandlerResponseLimitAndUpstreamErrors(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxResponseBytes = 10
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, lim, rtFunc(func(*http.Request) (*http.Response, error) {
		return jsonResp(200, `{"padding":"xxxxxxxxxxxxxxxx"}`), nil
	}))
	if w := do(h, "GET", "/api/v1/namespaces/apps/pods", ""); w.Code != 502 {
		t.Fatalf("oversize response: %d", w.Code)
	}
	h = newTestHandler(t, Config{Namespaces: []string{"apps"}}, DefaultLimits(), rtFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("dial refused")
	}))
	if w := do(h, "GET", "/api/v1/namespaces/apps/pods", ""); w.Code != 502 || !strings.Contains(w.Body.String(), "api_unreachable") {
		t.Fatalf("unreachable: %d %s", w.Code, w.Body)
	}
	h = newTestHandler(t, Config{Namespaces: []string{"apps"}}, DefaultLimits(), rtFunc(func(*http.Request) (*http.Response, error) {
		return jsonResp(200, `<html>`), nil
	}))
	if w := do(h, "GET", "/api/v1/namespaces/apps/pods", ""); w.Code != 502 {
		t.Fatalf("unfilterable body must fail closed: %d", w.Code)
	}
	h = newTestHandler(t, Config{Namespaces: []string{"apps"}}, DefaultLimits(), rtFunc(func(*http.Request) (*http.Response, error) {
		return jsonResp(302, ``), nil
	}))
	if w := do(h, "GET", "/api/v1/namespaces/apps/pods", ""); w.Code != 502 {
		t.Fatalf("redirect passed through: %d", w.Code)
	}
}

func TestHandlerRateAndInflight(t *testing.T) {
	lim := DefaultLimits()
	lim.Burst, lim.RPS = 2, 0.001
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, lim, rtFunc(func(*http.Request) (*http.Response, error) { return jsonResp(200, `{}`), nil }))
	codes := []int{}
	for i := 0; i < 3; i++ {
		codes = append(codes, do(h, "GET", "/version", "").Code)
	}
	if codes[0] != 200 || codes[1] != 200 || codes[2] != 429 {
		t.Fatalf("rate codes %v", codes)
	}

	lim = DefaultLimits()
	lim.MaxInflight = 1
	release := make(chan struct{})
	entered := make(chan struct{})
	var once sync.Once
	h = newTestHandler(t, Config{Namespaces: []string{"apps"}}, lim, rtFunc(func(*http.Request) (*http.Response, error) {
		once.Do(func() { close(entered) })
		<-release
		return jsonResp(200, `{}`), nil
	}))
	done := make(chan int)
	go func() { done <- do(h, "GET", "/version", "").Code }()
	<-entered
	if c := do(h, "GET", "/version", "").Code; c != 429 {
		t.Fatalf("inflight cap: %d", c)
	}
	close(release)
	if c := <-done; c != 200 {
		t.Fatalf("first request: %d", c)
	}
}

func TestHandlerStreamFiltersAndIdleTimeout(t *testing.T) {
	lim := DefaultLimits()
	lim.StreamIdleTimeout = 80 * time.Millisecond
	pr, pw := io.Pipe()
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, lim, rtFunc(func(r *http.Request) (*http.Response, error) {
		go func() {
			_, _ = pw.Write([]byte("start Bearer abcdefghijkl\n"))
			<-r.Context().Done()
			_ = pw.CloseWithError(r.Context().Err())
		}()
		return &http.Response{StatusCode: 200, Body: pr, Header: http.Header{}}, nil
	}))
	start := time.Now()
	w := do(h, "GET", "/api/v1/namespaces/apps/pods/p/log?follow=true", "")
	if time.Since(start) > 5*time.Second {
		t.Fatal("idle timeout did not end the stream")
	}
	if w.Code != 200 || strings.Contains(w.Body.String(), "abcdefghijkl") || !strings.Contains(w.Body.String(), "start Bearer [redacted]") {
		t.Fatalf("stream body %q", w.Body)
	}
}

func TestHandlerWatchLines(t *testing.T) {
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, DefaultLimits(), rtFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("timeoutSeconds") != "1800" {
			t.Errorf("watch timeout not forced: %s", r.URL.RawQuery)
		}
		return jsonResp(200, `{"type":"ADDED","object":{"kind":"Pod","spec":{"x":{"password":"p"}}}}`+"\n"+`{"type":"MODIFIED","object":{"kind":"Pod"}}`+"\n"), nil
	}))
	w := do(h, "GET", "/api/v1/namespaces/apps/pods?watch=true", "")
	lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
	if w.Code != 200 || len(lines) != 2 || strings.Contains(w.Body.String(), `"p"`) {
		t.Fatalf("watch body %q", w.Body)
	}
}

type blockingBody struct{ done chan struct{} }

func (b *blockingBody) Read([]byte) (int, error) { <-b.done; return 0, io.ErrClosedPipe }
func (b *blockingBody) Close() error {
	select {
	case <-b.done:
	default:
		close(b.done)
	}
	return nil
}

func TestHandlerSlowBodyTimesOut(t *testing.T) {
	lim := DefaultLimits()
	lim.BodyReadTimeout = 50 * time.Millisecond
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}, Writes: true}, lim, rtFunc(func(*http.Request) (*http.Response, error) { return jsonResp(200, `{}`), nil }))
	r := httptest.NewRequest("POST", "/api/v1/namespaces/apps/services", nil)
	r.Body, r.ContentLength = &blockingBody{done: make(chan struct{})}, -1
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	finished := make(chan struct{})
	go func() { h.ServeHTTP(w, r); close(finished) }()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("slow body held the request")
	}
	if w.Code != http.StatusRequestTimeout {
		t.Fatalf("code %d", w.Code)
	}
}

func TestHandlerStreamCap(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxStreams = 1
	pr, pw := io.Pipe()
	entered := make(chan struct{})
	var once sync.Once
	h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, lim, rtFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/version" {
			return jsonResp(200, `{}`), nil
		}
		once.Do(func() { close(entered) })
		go func() { <-r.Context().Done(); _ = pw.Close() }()
		return &http.Response{StatusCode: 200, Body: pr, Header: http.Header{}}, nil
	}))
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest("GET", "/api/v1/namespaces/apps/pods?watch=true", nil).WithContext(ctx)
	done := make(chan struct{})
	go func() { h.ServeHTTP(httptest.NewRecorder(), r); close(done) }()
	<-entered
	if c := do(h, "GET", "/api/v1/namespaces/apps/pods?watch=true", "").Code; c != 429 {
		t.Fatalf("second stream: %d", c)
	}
	if c := do(h, "GET", "/version", "").Code; c == 429 {
		t.Fatal("stream cap must not block plain requests")
	}
	cancel()
	<-done
}

func TestNewHandlerRejectsBadInput(t *testing.T) {
	p, _ := NewPolicy(Config{}, DefaultLimits())
	if _, err := NewHandler(p, nil, func() (string, error) { return "", nil }, "https://x"); err == nil {
		t.Error("nil upstream accepted")
	}
	if _, err := NewHandler(p, http.DefaultTransport, func() (string, error) { return "", nil }, "::"); err == nil {
		t.Error("bad base accepted")
	}
}

func TestHandlerStreamOversizedLineIsReported(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxLineBytes = 4096
	long := strings.Repeat("z", 10000)
	for _, tc := range []struct{ target, first, want string }{
		{"/api/v1/namespaces/apps/pods?watch=true", `{"type":"ADDED","object":{"kind":"Pod"}}`, `"type":"ERROR"`},
		{"/api/v1/namespaces/apps/pods/p/log?follow=true", "start", logTruncatedMarker},
	} {
		h := newTestHandler(t, Config{Namespaces: []string{"apps"}}, lim, rtFunc(func(*http.Request) (*http.Response, error) {
			return jsonResp(200, tc.first+"\n"+long+"\n"), nil
		}))
		body := do(h, "GET", tc.target, "").Body.String()
		lines := strings.Split(strings.TrimSpace(body), "\n")
		if len(lines) != 2 || !strings.Contains(lines[1], tc.want) || strings.Contains(body, "zzzz") {
			t.Fatalf("%s: body %q", tc.target, body)
		}
	}
}
