package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestNodeBaselinePreviewAndAccept(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "n1", Status: store.NodeStatusOnline}); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	save := func(hash string) {
		s := store.NodeSnapshot{"sshd": {Known: true, Data: json.RawMessage(`{"files":{"etc/x":"` + hash + `"}}`)}}
		if err := db.SaveNodeSnapshot(ctx, "n1", s, time.Now()); err != nil {
			t.Fatalf("save snapshot: %v", err)
		}
	}
	get := func() nodeBaselineResource {
		var res nodeBaselineResource
		if code := tlJSON(t, rt, cookie, http.MethodGet, "/api/v1/nodes/n1/baseline", ``, &res); code != http.StatusOK {
			t.Fatalf("get = %d", code)
		}
		return res
	}
	accept := func(revision string) int {
		return tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/nodes/n1/baseline/accept", `{"revision":"`+revision+`"}`, nil)
	}

	save("1")
	first := get()
	if !first.Pending || first.AcceptedAt != nil || len(first.Sections) != 1 || !slices.Equal(first.Sections[0].Added, []string{"file:etc/x"}) {
		t.Fatalf("first preview = %+v", first)
	}
	save("2")
	if code := accept(first.Revision); code != http.StatusConflict {
		t.Fatalf("accept of a replaced snapshot = %d, want 409", code)
	}
	if b, err := db.GetNodeBaseline(ctx, "n1"); err != nil || b.Accepted != nil {
		t.Fatalf("a refused accept must change nothing, got %+v err %v", b, err)
	}
	if code := accept(get().Revision); code != http.StatusOK {
		t.Fatalf("accept = %d", code)
	}
	if after := get(); after.Pending || after.AcceptedBy == "" {
		t.Fatalf("after accept = %+v", after)
	}
	save("3")
	if drift := get(); !drift.Pending || !slices.Equal(drift.Sections[0].Changed, []string{"file:etc/x"}) {
		t.Fatalf("drift preview = %+v", drift)
	}
	if code := tlJSON(t, rt, cookie, http.MethodGet, "/api/v1/nodes/none/baseline", ``, nil); code != http.StatusNotFound {
		t.Fatalf("get without snapshot = %d, want 404", code)
	}
}

func TestNodeBaselineRefusesAgentTokenWithRoot(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveNode(ctx, store.Node{ID: "n1", Name: "n1", Status: store.NodeStatusOnline}); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	snap := store.NodeSnapshot{"sshd": {Known: true, Data: json.RawMessage(`{"files":{"etc/x":"1"}}`)}}
	if err := db.SaveNodeSnapshot(ctx, "n1", snap, time.Now()); err != nil {
		t.Fatalf("save snapshot: %v", err)
	}
	before, err := db.GetNodeBaseline(ctx, "n1")
	if err != nil {
		t.Fatalf("get baseline: %v", err)
	}
	const plain = "baseline-agent-secret"
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "agent", Name: "agent", AgentName: "bot", TokenHash: hashToken(plain), Abilities: []string{AbilityRoot},
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}
	do := func(method, path, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		bearer(plain)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	if code := do(http.MethodGet, "/api/v1/nodes/n1/baseline", ""); code != http.StatusForbidden {
		t.Errorf("agent get = %d, want 403", code)
	}
	do(http.MethodPost, "/api/v1/nodes/n1/baseline/accept", `{"revision":"`+before.Revision+`"}`)
	if after, err := db.GetNodeBaseline(ctx, "n1"); err != nil || after.Accepted != nil {
		t.Errorf("agent accept must change nothing, got %+v err %v", after, err)
	}
}
