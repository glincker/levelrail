package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func shortenStreamRecheck(t *testing.T) {
	t.Helper()
	old := streamRecheckInterval
	streamRecheckInterval = 20 * time.Millisecond
	t.Cleanup(func() { streamRecheckInterval = old })
}

func waitClosed(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s did not end after access was revoked", what)
	}
}

func waitTerminalStarted(t *testing.T, fake *fakeTTYAppRuntime) {
	t.Helper()
	select {
	case <-fake.started:
	case <-time.After(5 * time.Second):
		t.Fatal("terminal never started")
	}
}

func TestTerminal_SessionRevocationEndsOpenSession(t *testing.T) {
	shortenStreamRecheck(t)
	fake := newFakeTTYAppRuntime()
	rt, cookie := newTerminalTestRouter(t, fake)
	_ = dialTestTerminal(t, rt, cookie, "")
	waitTerminalStarted(t, fake)
	rt.sessions.revoke(cookie.Value)
	waitClosed(t, fake.sess.closed, "terminal session")
}

func TestTerminal_PinnedSessionOriginRevocationEndsOpenSession(t *testing.T) {
	shortenStreamRecheck(t)
	fake := newFakeTTYAppRuntime()
	rt, _ := newTerminalTestRouter(t, fake)
	db, ok := rt.tokens.(*store.DB)
	if !ok {
		t.Fatal("test router tokens is not a *store.DB")
	}
	ctx := context.Background()
	uid, _ := tempRootUser(t, db, "pinned-term@example.com")
	_, ids, err := rt.mintOwnedToken(ctx, uid, "link", []string{AbilityRoot}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := rt.sessions.createPinned(ids.legacyID, []string{AbilityRoot}, "link")
	if err != nil {
		t.Fatal(err)
	}
	_ = dialTestTerminal(t, rt, &http.Cookie{Name: sessionCookieName, Value: tok}, "") //nolint:gosec // test cookie
	waitTerminalStarted(t, fake)
	if err := db.RevokeAPIToken(ctx, ids.legacyID); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, fake.sess.closed, "terminal session")
}

func TestTerminal_IAMDenyAttachedMidSessionEndsOpenSession(t *testing.T) {
	shortenStreamRecheck(t)
	fake := newFakeTTYAppRuntime()
	rt, cookie := newTerminalTestRouter(t, fake)
	_ = dialTestTerminal(t, rt, cookie, "")
	waitTerminalStarted(t, fake)
	userID, ok := rt.sessions.lookup(cookie.Value)
	if !ok {
		t.Fatal("session missing")
	}
	db, ok := rt.policies.(*store.DB)
	if !ok {
		t.Fatal("test router policies is not a *store.DB")
	}
	attachTestPolicy(t, db, "deny-web", "Deny", "*", "app:web", store.PrincipalTypeUser, userID)
	waitClosed(t, fake.sess.closed, "terminal session")
}

func TestTerminal_TokenRevocationEndsOpenSession(t *testing.T) {
	shortenStreamRecheck(t)
	fake := newFakeTTYAppRuntime()
	rt, _ := newTerminalTestRouter(t, fake)
	db, ok := rt.tokens.(*store.DB)
	if !ok {
		t.Fatal("test router tokens is not a *store.DB")
	}
	plain := seedMatrixToken(t, db, "term-tok", []string{AbilityRoot})

	server := httptest.NewServer(rt.Handler())
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/apps/web/terminal"
	conn, _, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + plain}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	waitTerminalStarted(t, fake)
	if err := db.RevokeAPIToken(context.Background(), "term-tok"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	waitClosed(t, fake.sess.closed, "terminal session")
}

func TestTerminal_RejectsCrossOriginUpgrade(t *testing.T) {
	fake := newFakeTTYAppRuntime()
	rt, cookie := newTerminalTestRouter(t, fake)
	server := httptest.NewServer(rt.Handler())
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/apps/web/terminal"

	_, resp, err := websocket.Dial(context.Background(), url, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": []string{cookie.String()}, "Origin": []string{"https://evil.example"}},
	})
	if err == nil {
		t.Fatal("cross-origin websocket upgrade succeeded, want it refused")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin upgrade response = %v, want 403", resp)
	}
	select {
	case <-fake.started:
		t.Fatal("a shell was opened for a cross-origin request")
	case <-time.After(200 * time.Millisecond):
	}
}

func TestTerminal_UnauthenticatedRefusedBeforeUpgrade(t *testing.T) {
	fake := newFakeTTYAppRuntime()
	rt, _ := newTerminalTestRouter(t, fake)
	server := httptest.NewServer(rt.Handler())
	t.Cleanup(server.Close)
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/api/v1/apps/web/terminal"

	_, resp, err := websocket.Dial(context.Background(), url, nil)
	if err == nil {
		t.Fatal("anonymous websocket upgrade succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous upgrade response = %v, want 401", resp)
	}
}

func TestStreamReauth_RevokedTokenEndsBlockedStream(t *testing.T) {
	shortenStreamRecheck(t)
	rt, db, _ := newPipelineRouter(t)
	plain := seedMatrixToken(t, db, "sse-tok", []string{AbilityRead})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /stream/{name}", rt.requireAbilityForResource(AbilityRead, appResourceFromPath,
		rt.withStreamReauth(appResourceFromPath, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		})))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+"/stream/web", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+plain)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })

	ended := make(chan struct{})
	go func() {
		buf := make([]byte, 16)
		for {
			if _, rerr := resp.Body.Read(buf); rerr != nil {
				close(ended)
				return
			}
		}
	}()

	select {
	case <-ended:
		t.Fatal("stream ended before any revocation")
	case <-time.After(100 * time.Millisecond):
	}
	if err := db.RevokeAPIToken(context.Background(), "sse-tok"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	waitClosed(t, ended, "SSE stream")
}

// crudOnStreamsResource lists handlers whose name matches the detector
// below only because they manage "streams" (TCP port-forward configs) as
// a plain CRUD resource; they return a normal JSON response and never
// hold a connection open, so withStreamReauth does not apply to them.
var crudOnStreamsResource = map[string]bool{
	"handleListAppStreams":  true,
	"handleCreateAppStream": true,
	"handleDeleteAppStream": true,
}

func TestStreamingRoutesAreWrappedForReauth(t *testing.T) {
	stream := regexp.MustCompile(`mux\.HandleFunc\("[A-Z]+ [^"]+", .*rt\.(handle\w*Stream\w*)`)
	files, err := filepath.Glob("routes*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no routes files: %v", err)
	}
	seen := 0
	for _, f := range files {
		src, err := os.ReadFile(f) //nolint:gosec // globbed routes files in the package dir
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(src), "\n") {
			if m := stream.FindStringSubmatch(line); m != nil {
				if crudOnStreamsResource[m[1]] {
					continue
				}
				seen++
				if !strings.Contains(line, "withStreamReauth(") {
					t.Errorf("%s registers %s without withStreamReauth, so a revoked caller keeps its stream", f, m[1])
				}
			}
		}
	}
	if seen < 6 {
		t.Fatalf("found only %d streaming routes, the pattern has drifted", seen)
	}
}

// readUntilClosed closes the returned channel when r stops delivering.
func readUntilClosed(r io.Reader) <-chan struct{} {
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = io.Copy(io.Discard, r)
	}()
	return ended
}

func openTestStream(t *testing.T, rt *Router, path string, auth http.Header) <-chan struct{} {
	t.Helper()
	server := httptest.NewServer(rt.Handler())
	t.Cleanup(server.Close)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = auth
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open stream = %d", resp.StatusCode)
	}
	return readUntilClosed(resp.Body)
}

func stillOpen(t *testing.T, ended <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ended:
		t.Fatalf("%s ended while access was still good", what)
	case <-time.After(150 * time.Millisecond):
	}
}

func dialTestTunnel(t *testing.T, rt *Router, path string, cookie *http.Cookie) <-chan struct{} {
	t.Helper()
	server := httptest.NewServer(rt.Handler())
	t.Cleanup(server.Close)
	ws, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(server.URL, "http")+path,
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie.String()}}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return readUntilClosed(websocket.NetConn(context.Background(), ws, websocket.MessageBinary))
}

func TestDomainsWatch_RevokedTokenEndsStream(t *testing.T) {
	shortenStreamRecheck(t)
	rt, db := newTestRouter(t)
	plain := seedMatrixToken(t, db, "watch-tok", []string{AbilityRead})
	ended := openTestStream(t, rt, "/api/v1/domains/watch", http.Header{"Authorization": {"Bearer " + plain}})
	stillOpen(t, ended, "domains watch")
	if err := db.RevokeAPIToken(context.Background(), "watch-tok"); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, ended, "domains watch")
}

func TestDockerEvents_LosingRootEndsStream(t *testing.T) {
	shortenStreamRecheck(t)
	rt, db := newAppTunnelRouter(t, 8080)
	u := storeUserWithAbilitiesForTest(t, db, "ops@example.com", []string{AbilityRoot})
	ended := openTestStream(t, rt, "/api/v1/system/docker/events", http.Header{"Cookie": {sessionCookieForTest(t, rt, u.ID).String()}})
	stillOpen(t, ended, "docker events")
	// Read access alone is not enough to keep a root stream.
	if err := db.UpdateUserAbilities(context.Background(), u.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	waitClosed(t, ended, "docker events")
}

func TestRootStreamReauth_KeepsDemoVisitor(t *testing.T) {
	shortenStreamRecheck(t)
	e := newDemoTestEnv(t)
	req := authedRequest(t, e.cookie, http.MethodGet, "/api/v1/system/docker/events", "")
	req = req.WithContext(context.WithValue(req.Context(), demoCtxKey{}, true))
	e.rt.withRootStreamReauth(func(_ http.ResponseWriter, r *http.Request) {
		stillOpen(t, r.Context().Done(), "demo stream")
	})(httptest.NewRecorder(), req)
}

func TestAppTunnel_IAMDenyEndsOpenTunnel(t *testing.T) {
	shortenStreamRecheck(t)
	rt, db := newAppTunnelRouter(t, echoListener(t))
	u := storeUserWithAbilitiesForTest(t, db, "ops@example.com", []string{AbilityRoot})
	ended := dialTestTunnel(t, rt, "/api/v1/apps/web/tunnel", sessionCookieForTest(t, rt, u.ID))
	stillOpen(t, ended, "app tunnel")
	attachTestPolicy(t, db, "deny-web", "Deny", "*", "app:web", store.PrincipalTypeUser, u.ID)
	waitClosed(t, ended, "app tunnel")
}

func TestDatabaseTunnel_RecheckFollowsTheTunnelAction(t *testing.T) {
	shortenStreamRecheck(t)
	rt, db, fake := newViewerTestRouter(t, echoOnEnginePort(t))
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true, Networks: []docker.ContainerNetwork{{Name: "bridge", IPAddress: "127.0.0.1"}}}
	u := storeUserWithAbilitiesForTest(t, db, "dev@example.com", []string{AbilityRead})
	action := string(dbauthz.ActionTunnel)
	attachTestPolicy(t, db, "allow-tunnel", "Allow", action, "database:main", store.PrincipalTypeUser, u.ID)
	ended := dialTestTunnel(t, rt, "/api/v1/databases/main/tunnel", sessionCookieForTest(t, rt, u.ID))
	// The caller holds no root, only the tunnel action, and must keep the connection.
	stillOpen(t, ended, "database tunnel")
	attachTestPolicy(t, db, "deny-tunnel", "Deny", action, "database:main", store.PrincipalTypeUser, u.ID)
	waitClosed(t, ended, "database tunnel")
}
