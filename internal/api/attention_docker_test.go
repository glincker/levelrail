package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/attention"
)

type fixedDockerPinger struct{ err error }

func (p fixedDockerPinger) Ping(context.Context) error { return p.err }

func TestAttentionDockerDown(t *testing.T) {
	rt, db := newTestRouter(t)
	req := authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/attention/feed", "")
	admin := req.WithContext(context.WithValue(req.Context(), teamScopeKey{}, (*teamScope)(nil)))
	root := []string{AbilityRoot}
	rt.dash.ttl = 0

	rt.dockerPinger = nil
	if got := rt.dockerDownAttentionItems(admin, root); got != nil {
		t.Fatalf("no pinger: %+v", got)
	}
	rt.dockerPinger = fixedDockerPinger{}
	if got := rt.dockerDownAttentionItems(admin, root); got != nil {
		t.Fatalf("healthy: %+v", got)
	}
	rt.dockerPinger = fixedDockerPinger{err: errors.New("dial unix /run/secret.sock: refused")}
	got := rt.dockerDownAttentionItems(admin, root)
	if len(got) != 1 || got[0].Kind != attention.KindDockerDown || got[0].Severity != attention.Critical || strings.Contains(got[0].Detail, "secret.sock") {
		t.Fatalf("down: %+v", got)
	}
	if got := rt.dockerDownAttentionItems(admin, []string{AbilityRead}); got != nil {
		t.Fatalf("reader saw %+v", got)
	}

	fakeManagedVM(t)
	got = rt.dockerDownAttentionItems(admin, root)
	if len(got) != 1 || !strings.Contains(got[0].Detail, "vm restart") || strings.Contains(got[0].Detail, "sudo") {
		t.Fatalf("managed VM: %+v", got)
	}
}
