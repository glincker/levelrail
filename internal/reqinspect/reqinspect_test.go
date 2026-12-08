package reqinspect

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testStore(lim Limits, now *time.Time) *Store {
	return NewStore(func(context.Context) Limits { return lim }, func() time.Time { return *now })
}

func capture(t *testing.T, s *Store, r *http.Request, at time.Time, read bool) {
	t.Helper()
	c := s.Begin("web", "web.example.com", r, at)
	if c != nil && read && r.Body != nil {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Fatal(err)
		}
	}
	c.Finish(http.StatusOK, time.Millisecond)
}

func start(t *testing.T, s *Store, d time.Duration) {
	t.Helper()
	if _, err := s.Start(context.Background(), "web", d); err != nil {
		t.Fatal(err)
	}
}

func TestMaskingHidesSecrets(t *testing.T) {
	t.Parallel()
	const secret = "hunter2value"
	tests := []struct{ name, contentType, body string }{
		{"json", "application/json", `{"user":"a","password":"` + secret + `","nested":[{"api_key":"` + secret + `"}]}`},
		{"form", "application/x-www-form-urlencoded", "a=1&client_secret=" + secret},
		{"multipart", "multipart/form-data; boundary=b", "--b\r\nContent-Disposition: form-data; name=\"token\"\r\n\r\n" + secret + "\r\n--b--\r\n"},
		{"xml", "application/xml", "<a><password>" + secret + `</password><b token="` + secret + `"/></a>`},
		{"json sent as a form", "application/x-www-form-urlencoded", `{"password":"` + secret + `"}`},
		{"json in a form field", "application/x-www-form-urlencoded", "payload=%7B%22token%22%3A%22" + secret + "%22%7D"},
		{"xml cdata", "application/xml", "<a><password><![CDATA[" + secret + "]]></password><b><![CDATA[<token>" + secret + "</token>]]></b></a>"},
		{"secret names", "application/json", `{"hmac":"` + secret + `","x-sig":"` + secret + `","pw":"` + secret + `","x-pass":"` + secret + `"}`},
		{"html input", "text/html", `<input type="hidden" name="csrf_token" value="` + secret + `"><input value=` + secret + ` type=password><param name="pw">` + secret + `</param>`},
		{"broken json", "application/json", `{"password":{"v":"` + secret},
	}
	now := time.Now()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := testStore(DefaultLimits(), &now)
			start(t, s, time.Minute)
			r := httptest.NewRequest(http.MethodPost, "/hook?access_token="+secret+"&page=2", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", tt.contentType)
			for _, h := range []string{"Authorization", "Cookie", "Set-Cookie", "Proxy-Authorization", "X-Hub-Signature-256", "X-Api-Key"} {
				r.Header.Set(h, secret)
			}
			r.Header.Set("Referer", "https://x.test/?token="+secret)
			capture(t, s, r, now, true)
			d := s.Records(context.Background(), "web")[0].Detail()
			var all strings.Builder
			all.WriteString(d.Query + d.Path + d.Body)
			for _, vs := range d.Headers {
				all.WriteString(strings.Join(vs, " "))
			}
			if strings.Contains(all.String(), secret) {
				t.Fatalf("secret leaked: %s", all.String())
			}
			if !strings.Contains(d.Query, "page=2") {
				t.Fatalf("ordinary query lost: %q", d.Query)
			}
		})
	}
}

func TestCapsAndTruncation(t *testing.T) {
	t.Parallel()
	now := time.Now()
	lim := DefaultLimits()
	lim.MaxRequests, lim.MaxBodyBytes = 2, 4
	s := testStore(lim, &now)
	start(t, s, time.Minute)

	r := httptest.NewRequest(http.MethodPost, "/big", strings.NewReader("abcdefgh"))
	c := s.Begin("web", "web.example.com", r, now)
	got, err := io.ReadAll(r.Body)
	if err != nil || string(got) != "abcdefgh" {
		t.Fatalf("upstream saw %q, %v", got, err)
	}
	c.Finish(200, 0)
	rec := s.Records(context.Background(), "web")[0]
	if !rec.Truncated || string(rec.Body) != "abcd" || rec.BodyBytes != 8 || rec.Summary().Replayable {
		t.Fatalf("truncation = %+v", rec)
	}
	capture(t, s, httptest.NewRequest(http.MethodPost, "/unread", strings.NewReader("ab")), now, false)
	if !s.Records(context.Background(), "web")[0].Truncated {
		t.Fatal("unread body must be marked truncated")
	}
	capture(t, s, httptest.NewRequest(http.MethodGet, "/3", nil), now, true)
	st := s.Status(context.Background(), "web")
	if st.Requests != 2 || st.Dropped != 1 {
		t.Fatalf("ring = %+v", st)
	}
	if s.inflight != 0 {
		t.Fatalf("inflight = %d", s.inflight)
	}

	lim.MaxRequests, lim.MaxTotalBytes = 100, 700
	small := testStore(lim, &now)
	start(t, small, time.Minute)
	for range 10 {
		capture(t, small, httptest.NewRequest(http.MethodGet, "/x", nil), now, true)
	}
	if st := small.Status(context.Background(), "web"); st.Bytes > 700 || st.Requests == 0 {
		t.Fatalf("global cap = %+v", st)
	}
}

func TestExpiryAndStop(t *testing.T) {
	t.Parallel()
	now := time.Now()
	s := testStore(DefaultLimits(), &now)
	if s.Armed(now) {
		t.Fatal("armed before start")
	}
	if _, err := s.Start(context.Background(), "web", 2*time.Hour); !errors.Is(err, ErrDuration) {
		t.Fatalf("over max = %v", err)
	}
	start(t, s, 0)
	if !s.Armed(now) || !s.Armed(now.Add(14*time.Minute)) || s.Armed(now.Add(16*time.Minute)) {
		t.Fatal("default duration not applied")
	}
	capture(t, s, httptest.NewRequest(http.MethodGet, "/in", nil), now, true)
	now = now.Add(20 * time.Minute)
	if c := s.Begin("web", "web.example.com", httptest.NewRequest(http.MethodGet, "/late", nil), now); c != nil {
		t.Fatal("captured after expiry")
	}
	if st := s.Status(context.Background(), "web"); st.Active || st.Requests != 1 {
		t.Fatalf("after expiry = %+v", st)
	}
	if !s.Stop("web") || len(s.Records(context.Background(), "web")) != 0 || s.total != 0 {
		t.Fatal("stop must discard")
	}
}

func TestReplayOnlyReachesTheCapturingListener(t *testing.T) {
	t.Parallel()
	var gotHost, gotAuth, gotBody string
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		b, _ := io.ReadAll(r.Body)
		gotHost, gotAuth, gotBody = r.Host, r.Header.Get("Authorization"), string(b)
		w.Header().Set("Set-Cookie", "sid=topsecret")
		w.Header().Set("Location", "http://169.254.169.254/")
		w.WriteHeader(http.StatusFound)
		_, _ = w.Write([]byte(`{"token":"topsecret"}`))
	}))
	t.Cleanup(srv.Close)
	local, err := net.ResolveTCPAddr("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s := testStore(DefaultLimits(), &now)
	start(t, s, time.Minute)
	r := httptest.NewRequest(http.MethodPost, "/hook", strings.NewReader("payload"))
	r.Host = "web.example.com"
	r.Header.Set("Authorization", "Bearer original")
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(local)))
	capture(t, s, r, now, true)
	id := s.Records(context.Background(), "web")[0].ID

	owner := map[string]string{"web.example.com": "web"}
	res, err := s.Replay(context.Background(), "web", id, func(h string) string { return owner[h] })
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusFound || hits != 1 || gotHost != "web.example.com" || gotAuth != "" || strings.Join(res.OmittedHeaders, ",") != "Authorization" || gotBody != "payload" {
		t.Fatalf("replay = %+v host=%q hits=%d", res, gotHost, hits)
	}
	if strings.Contains(res.Body+strings.Join(res.Headers["Set-Cookie"], ""), "topsecret") {
		t.Fatalf("response leaked: %+v", res)
	}
	lim := DefaultLimits()
	lim.ReplayCredentials = true
	s.limits = func(context.Context) Limits { return lim }
	res, err = s.Replay(context.Background(), "web", id, func(h string) string { return owner[h] })
	if err != nil || gotAuth != "Bearer original" || len(res.OmittedHeaders) != 0 {
		t.Fatalf("opted in replay = %+v auth=%q err=%v", res, gotAuth, err)
	}
	s.Records(context.Background(), "web")[0].Rejected = true
	if _, err := s.Replay(context.Background(), "web", id, func(h string) string { return owner[h] }); !errors.Is(err, ErrRejected) {
		t.Fatalf("rejected record = %v", err)
	}
	s.Records(context.Background(), "web")[0].Rejected = false
	owner["web.example.com"] = "other"
	if _, err := s.Replay(context.Background(), "web", id, func(h string) string { return owner[h] }); !errors.Is(err, ErrTarget) {
		t.Fatalf("moved host = %v", err)
	}
	if _, err := s.Replay(context.Background(), "other", id, func(string) string { return "other" }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another app's record = %v", err)
	}
	nonce, release, err := s.registerReplay("web")
	if err != nil {
		t.Fatal(err)
	}
	probe := httptest.NewRequest(http.MethodGet, "/", nil)
	probe.Header.Set(ReplayHeader, nonce)
	if s.ReplayAllowed(probe, "other") || !s.ReplayAllowed(probe, "web") {
		t.Fatal("replay must be pinned to its app")
	}
	release()
	if s.Replaying() {
		t.Fatal("replay not released")
	}
}

func TestReplayStripsClientAddressHeaders(t *testing.T) {
	t.Parallel()
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Clone() }))
	t.Cleanup(srv.Close)
	now := time.Now()
	s := testStore(DefaultLimits(), &now)
	start(t, s, time.Minute)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	names := []string{"X-Real-Ip", "Cf-Connecting-Ip", "True-Client-Ip", "X-Client-Ip", "X-Edge-Visitor", "X-Forwarded-For"}
	for _, h := range names {
		r.Header.Set(h, "203.0.113.9")
	}
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, srv.Listener.Addr()))
	capture(t, s, r, now, true)
	id := s.Records(context.Background(), "web")[0].ID
	owner := func(string) string { return "web" }
	if _, err := s.Replay(context.Background(), "web", id, owner, "x-edge-visitor"); err != nil {
		t.Fatal(err)
	}
	for _, h := range names {
		if got.Get(h) != "" {
			t.Errorf("%s was replayed", h)
		}
	}
}

func TestRetentionBudgetAndLockFreePath(t *testing.T) {
	t.Parallel()
	now := time.Now()
	lim := DefaultLimits()
	lim.Retention, lim.MaxTotalBytes = time.Minute, 2000
	s := testStore(lim, &now)
	start(t, s, time.Minute)

	// Stored records and requests in flight share one cap, headers included.
	capture(t, s, httptest.NewRequest(http.MethodGet, "/stored", nil), now, true)
	var open []*Capture
	for range 10 {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", 500)))
		r.Header.Set("X-Large", strings.Repeat("h", 300))
		if c := s.Begin("web", "web.example.com", r, now); c != nil {
			_, _ = io.Copy(io.Discard, r.Body)
			open = append(open, c)
		}
		if s.total+s.inflight > 2000 {
			t.Fatalf("over budget: stored %d inflight %d", s.total, s.inflight)
		}
	}
	for _, c := range open {
		c.Release()
	}
	if len(open) == 0 || s.inflight != 0 {
		t.Fatalf("open=%d inflight=%d", len(open), s.inflight)
	}

	// Holding the lock proves an app without a capture never asks for it.
	s.mu.Lock()
	if s.Begin("quiet", "quiet.example.com", httptest.NewRequest(http.MethodGet, "/", nil), now) != nil {
		t.Error("captured an app with no capture")
	}
	s.mu.Unlock()

	capture(t, s, httptest.NewRequest(http.MethodGet, "/kept", nil), now, true)
	now = now.Add(90 * time.Second)
	if len(s.Records(context.Background(), "web")) == 0 {
		t.Fatal("dropped before the retention time")
	}
	now = now.Add(time.Minute)
	s.Sweep(context.Background())
	if len(s.sessions) != 0 || s.total != 0 {
		t.Fatalf("kept after retention: %d sessions, %d bytes", len(s.sessions), s.total)
	}
}

func TestReplayMarkerFromAClientIsDropped(t *testing.T) {
	t.Parallel()
	s := &Store{}
	r := httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil)
	r.Header.Set(ReplayHeader, "forged")
	if !s.ReplayAllowed(r, "web") {
		t.Fatal("a forged marker must not block the request")
	}
	if got := r.Header.Get(ReplayHeader); got != "" {
		t.Fatalf("forged marker forwarded: %q", got)
	}
}
