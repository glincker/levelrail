package apiclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/desktopmode"
)

func TestLocalDashboardNameMatchesServer(t *testing.T) {
	if localDashboardHost != desktopmode.Host {
		t.Fatalf("client pins %q, server serves %q", localDashboardHost, desktopmode.Host)
	}
}

func TestPinnedTransportDialsLoopbackAndSkipsProxy(t *testing.T) {
	holdForward(t)
	var dialed []string
	base := &http.Transport{
		Proxy: func(*http.Request) (*url.URL, error) { return url.Parse("http://proxy.invalid:3128") },
		DialContext: func(_ context.Context, _, addr string) (net.Conn, error) {
			dialed = append(dialed, addr)
			return nil, errors.New("stop here")
		},
	}
	tr := newPinnedTransport(base)
	for _, u := range []string{"http://levelrail.localhost:4321/x", "http://LevelRail.localhost:4322/x", "http://a.levelrail.localhost:4323/x"} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
		if _, err := tr.RoundTrip(req); err == nil {
			t.Fatal("expected the stub dial error")
		}
	}
	if got := strings.Join(dialed, " "); got != "127.0.0.1:4321 127.0.0.1:4322 127.0.0.1:4323" {
		t.Fatalf("dialed %q", got)
	}
}

func TestClientSendsTokenToLocalNameOnLoopback(t *testing.T) {
	holdForward(t)
	var host, auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, auth = r.Host, r.Header.Get("Authorization")
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	if _, err := NewClient("http://levelrail.localhost:"+port, "tok").ListApps(context.Background()); err != nil {
		t.Fatal(err)
	}
	if host != "levelrail.localhost:"+port || auth != "Bearer tok" {
		t.Fatalf("host %q auth %q", host, auth)
	}
}

func TestLookAlikeNamesStayRefused(t *testing.T) {
	t.Setenv(EnvInsecureHTTP, "")
	for _, h := range []string{
		"levelrail.localhost.evil.com", "xlevelrail.localhost", "a.levelrail.localhost", "levelrail.localhost.",
		"other.localhost", "levelraİl.localhost", "levelrail.localhoſt",
	} {
		_, err := NewClient("http://"+h+":1", "tok").ListApps(context.Background())
		if err == nil || !strings.Contains(err.Error(), "refusing to send credentials") {
			t.Errorf("%q: err = %v, want a cleartext refusal", h, err)
		}
	}
	if isLocalDashboardHost("levelraİl.localhost") || isPinnedHost("levelrail.localhost.evil.com") {
		t.Error("look-alike treated as the local name")
	}
	// Callers that do not use the pinned transport keep refusing the name.
	if CheckCleartextHTTP("http://levelrail.localhost:1", false, func(string) (string, bool) { return "", false }) == nil {
		t.Error("the unpinned check must still refuse levelrail.localhost")
	}
}
