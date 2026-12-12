package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNodeWakeSetAndSend(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "node_w", "sleepy")
	var dialed string
	rt.wakeDial = func(_ context.Context, _, addr string) (net.Conn, error) {
		dialed = addr
		c1, c2 := net.Pipe()
		go func() { _, _ = c2.Read(make([]byte, 200)) }()
		return c1, nil
	}
	do := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/nodes/node_w/wake", body))
		return rec
	}
	if rec := do(http.MethodPost, ""); rec.Code != http.StatusConflict {
		t.Fatalf("wake without mac = %d", rec.Code)
	}
	if rec := do(http.MethodPut, `{"mac":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mac = %d", rec.Code)
	}
	if rec := do(http.MethodPut, `{"mac":"AA-BB-CC-DD-EE-FF","broadcast":"8.8.8.8"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("public broadcast = %d", rec.Code)
	}
	if rec := do(http.MethodPut, `{"mac":"AA-BB-CC-DD-EE-FF","broadcast":"192.168.1.255"}`); rec.Code != http.StatusOK {
		t.Fatalf("set = %d %s", rec.Code, rec.Body.String())
	}
	rec := do(http.MethodPost, "")
	if rec.Code != http.StatusAccepted || dialed != "192.168.1.255:9" || !strings.Contains(rec.Body.String(), "last_wake_at") {
		t.Fatalf("wake = %d dialed %q body %s", rec.Code, dialed, rec.Body.String())
	}
}
