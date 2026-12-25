package tracking

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

var openOptions = ClientOptions{Guard: trafficpolicy.EgressGuard{AllowPrivate: true, AllowLoopback: true}, Timeout: 5 * time.Second}

func TestParseBaseURL(t *testing.T) {
	for _, tc := range []struct {
		raw       string
		allowHTTP bool
		want      string
	}{
		{"https://errors.example.com/", false, "https://errors.example.com"},
		{"http://errors.example.com", false, ""},
		{"http://10.0.0.5:8000", true, "http://10.0.0.5:8000"},
		{"https://user:pass@errors.example.com", false, ""},
		{"https://errors.example.com?x=1", false, ""},
		{"https://errors.example.com#x", false, ""},
		{"ftp://errors.example.com", true, ""},
		{"", false, ""},
	} {
		got, err := ParseBaseURL(tc.raw, tc.allowHTTP)
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("ParseBaseURL(%q, %t) = %q, %v, want %q", tc.raw, tc.allowHTTP, got, err, tc.want)
		}
	}
}

func TestClientRefusesPrivateAddressBeforeSendingTheKey(t *testing.T) {
	hit := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	t.Cleanup(srv.Close)
	p, err := New(Grafana, srv.URL, "", "", "k", ClientOptions{Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Check(t.Context()); !errors.Is(err, trafficpolicy.ErrBlockedTarget) || hit {
		t.Fatalf("err = %v, reached = %t, want a refusal before the request", err, hit)
	}
}

func TestPlainHTTPNeverReachesAPublicAddress(t *testing.T) {
	p, err := New(Grafana, "http://203.0.113.5", "", "", "k", openOptions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Check(t.Context()); !errors.Is(err, ErrPlainHTTP) {
		t.Fatalf("err = %v, want a refusal before the key leaves", err)
	}
}

func TestUnavailableIsNotARefusal(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	p, err := New(Grafana, srv.URL, "", "", "k", openOptions)
	if err != nil {
		t.Fatal(err)
	}
	for code, want := range map[int]bool{http.StatusBadGateway: true, http.StatusTooManyRequests: true, http.StatusForbidden: false, http.StatusBadRequest: false} {
		status = code
		if _, err := p.Check(t.Context()); errors.Is(err, ErrUnavailable) != want {
			t.Errorf("%d = %v, unavailable want %t", code, err, want)
		}
	}
	srv.Close()
	if _, err := p.Check(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("closed server = %v, want unavailable", err)
	}
}

func TestClientNeverFollowsRedirectsOrEchoesTheAnswer(t *testing.T) {
	const key = "topsecret"
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	t.Cleanup(other.Close)
	status := http.StatusFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", other.URL)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "Bearer "+key)
	}))
	t.Cleanup(srv.Close)
	p, err := New(Grafana, srv.URL, "", "", key, openOptions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Check(t.Context()); err == nil || leaked {
		t.Fatalf("redirect: err = %v, followed = %t", err, leaked)
	}
	status = http.StatusForbidden
	_, err = p.Check(t.Context())
	if !errors.Is(err, ErrUnauthorized) || strings.Contains(Message(err), "topsecret") {
		t.Fatalf("refusal = %v", err)
	}
}

func TestSentryReleaseAndTestEvent(t *testing.T) {
	bodies := map[string]string{}
	var auth string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies[r.Method+" "+r.URL.Path] = string(b)
		switch r.URL.Path {
		case "/api/0/organizations/":
			_, _ = io.WriteString(w, `[{"slug":"acme"}]`)
		case "/api/0/organizations/acme/projects/":
			_, _ = io.WriteString(w, `[{"id":"7","slug":"web","name":"web"}]`)
		case "/api/0/projects/acme/web/keys/":
			_, _ = io.WriteString(w, `[{"isActive":false,"dsn":{"public":"https://old@x/7"}},{"dsn":{"public":"`+strings.Replace(srv.URL, "http://", "http://pub@", 1)+`/7"}}]`)
		case "/api/0/organizations/acme/releases/":
			w.WriteHeader(http.StatusCreated)
		case "/api/7/envelope/":
			auth = r.Header.Get("Authorization") + r.Header.Get("X-Sentry-Auth")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	p, err := New(GlitchTip, srv.URL, "", "", "k", openOptions)
	if err != nil {
		t.Fatal(err)
	}
	if org, err := p.Check(t.Context()); err != nil || org != "acme" {
		t.Fatalf("Check() = %q, %v", org, err)
	}
	project := Project{ID: "7", Slug: "web"}
	release := Release{Version: "abc", CommitSHA: "abc", App: "web", Environment: "production", FinishedAt: time.Now()}
	if err := p.MarkRelease(t.Context(), project, release); err != nil {
		t.Fatalf("GlitchTip without deploys must still record the release: %v", err)
	}
	var sent struct {
		Version  string   `json:"version"`
		Projects []string `json:"projects"`
	}
	if err := json.Unmarshal([]byte(bodies["POST /api/0/organizations/acme/releases/"]), &sent); err != nil || sent.Version != "abc" || len(sent.Projects) != 1 {
		t.Errorf("release body = %+v, %v", sent, err)
	}
	if err := p.SendTest(t.Context(), project); err != nil {
		t.Fatalf("SendTest() = %v", err)
	}
	if !strings.Contains(auth, "sentry_key=pub") || strings.Contains(auth, "Bearer") {
		t.Errorf("event auth = %q, want the public key only", auth)
	}

	strict, err := New(Sentry, srv.URL, "acme", "", "k", openOptions)
	if err != nil {
		t.Fatal(err)
	}
	if err := strict.MarkRelease(t.Context(), project, release); !errors.Is(err, ErrNotFound) {
		t.Errorf("Sentry deploy refusal = %v, want it reported", err)
	}
}

func TestCountNew(t *testing.T) {
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	issues := []Issue{
		{Title: "before", FirstSeen: at.Add(-time.Second)},
		{Title: "at", FirstSeen: at},
		{Title: "later", FirstSeen: at.Add(time.Hour)},
		{Title: TestEventMessage, FirstSeen: at.Add(time.Minute)},
	}
	if n := CountNew(issues, at, time.Time{}); n != 2 {
		t.Errorf("open window = %d, want 2", n)
	}
	if n := CountNew(issues, at, at.Add(time.Hour)); n != 1 {
		t.Errorf("closed window = %d, want 1", n)
	}
}
