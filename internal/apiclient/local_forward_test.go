package apiclient

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/coder/websocket"
)

// holdForward fakes the ownership check; the returned flag says whether the forward is held.
func holdForward(t *testing.T) *atomic.Bool {
	t.Helper()
	held := &atomic.Bool{}
	held.Store(true)
	t.Cleanup(SetLocalForwardCheck(func(context.Context, string) error {
		if held.Load() {
			return nil
		}
		return errors.New("forward not held")
	}))
	return held
}

type countingServer struct {
	requests, withAuth atomic.Int32
	port               string
}

func newCountingServer(t *testing.T) *countingServer {
	t.Helper()
	s := &countingServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		if r.Header.Get("Authorization") != "" {
			s.withAuth.Add(1)
		}
		switch {
		case r.URL.Path == instancePath:
			_, _ = w.Write([]byte(`{"instance_id":"i1","fingerprint":"f1"}`))
		case strings.HasSuffix(r.URL.Path, "/tunnel"):
			if ws, err := websocket.Accept(w, r, nil); err == nil {
				_ = ws.Close(websocket.StatusNormalClosure, "")
			}
		default:
			_, _ = w.Write([]byte("[]"))
		}
	}))
	t.Cleanup(srv.Close)
	_, s.port, _ = net.SplitHostPort(srv.Listener.Addr().String())
	return s
}

func TestLocalRequestsStopWhenForwardIsNotHeld(t *testing.T) {
	ResetServerPins()
	t.Cleanup(ResetServerPins)
	held := holdForward(t)
	s := newCountingServer(t)
	base := "http://levelrail.localhost:" + s.port
	registerTokenPin("pinned-tok", tokenPin{pin: ServerPin{InstanceID: "i1", Fingerprint: "f1"}, enforce: true})
	c := NewClient(base, "pinned-tok")
	ctx := context.Background()
	if _, err := c.ListApps(ctx); err != nil {
		t.Fatal(err)
	}
	conn, err := c.DialDatabaseTunnel(ctx, "main")
	if err != nil {
		t.Fatalf("tunnel while held: %v", err)
	}
	_ = conn.Close()

	held.Store(false)
	before, auth := s.requests.Load(), s.withAuth.Load()
	if _, err := c.ListApps(ctx); err == nil {
		t.Error("plain call succeeded without the forward")
	}
	if _, err := c.DialDatabaseTunnel(ctx, "main"); err == nil {
		t.Error("tunnel dial succeeded without the forward")
	}
	if _, err := NewClient(base, "other-tok").ListApps(ctx); err == nil {
		t.Error("another token went through without the forward")
	}
	if s.requests.Load() != before || s.withAuth.Load() != auth {
		t.Fatalf("listener got %d requests, %d with Authorization", s.requests.Load()-before, s.withAuth.Load()-auth)
	}
	pinState.mu.Lock()
	cached := len(pinState.verified)
	pinState.mu.Unlock()
	if cached != 0 {
		t.Errorf("%d cached verifications survived a dial failure", cached)
	}
}

// The real check: a listener that is not the VM's ssh forward never gets a request.
func TestRealForwardCheckRefusesAnOrdinaryListener(t *testing.T) {
	s := newCountingServer(t)
	if _, err := NewClient("http://levelrail.localhost:"+s.port, "tok").ListApps(context.Background()); err == nil {
		t.Fatal("expected a refusal")
	}
	if s.requests.Load() != 0 {
		t.Fatalf("listener got %d requests", s.requests.Load())
	}
}

func TestLocalLoginTokenNeverLeavesTheLocalName(t *testing.T) {
	holdForward(t)
	s := newCountingServer(t)
	setTestHome(t, t.TempDir())
	if err := WriteCredentialsFile("cli", LocalProfile, Credentials{APIURL: "http://levelrail.localhost:" + s.port, Token: "local-only-tok", TokenID: "id1"}, noProtect); err != nil {
		t.Fatal(err)
	}
	none := func(string) (string, bool) { return "", false }
	tok := ResolveToken("", none, "cli", LocalProfile)
	if _, err := NewClient("http://127.0.0.1:"+s.port, tok).ListApps(context.Background()); err == nil || !strings.Contains(err.Error(), "refusing to send the local VM login") {
		t.Fatalf("err = %v", err)
	}
	if s.withAuth.Load() != 0 {
		t.Fatal("the token reached another address")
	}
	creds, err := ReadCredentialsFile("cli", LocalProfile)
	if err != nil || creds.TokenID != "id1" {
		t.Fatalf("token id not persisted: %v %q", err, creds.TokenID)
	}
}
