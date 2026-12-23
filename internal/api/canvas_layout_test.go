package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestCanvasLayoutAPI(t *testing.T) {
	h := newCodeHarness(t, false)
	env := map[string]string{"LEVELRAIL_CANVAS_LAYOUT_MAX_NODES": "10", "LEVELRAIL_CANVAS_LAYOUT_COORD_BOUND": "1000"}
	h.rt.runtimeSettings = runtimesettings.New(h.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range []string{"p1", "p2"} {
		if err := h.db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	apps := map[string]string{"web": "p1", "secret": "p1", "other": "p2"}
	for i := range 10 {
		apps[fmt.Sprintf("a%d", i)] = "p1"
	}
	for name, project := range apps {
		if err := h.db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", ProjectID: project}); err != nil {
			t.Fatal(err)
		}
		if err := h.db.UpdateServiceProject(ctx, name, project); err != nil {
			t.Fatal(err)
		}
	}
	// A writer who may not see the app named secret nor open project p2.
	lim := store.User{ID: "user_lim", Email: "lim@example.com", DisplayName: "Lim", Abilities: []string{AbilityRead, AbilityWrite}, CreatedAt: time.Now()}
	if err := h.db.CreateUser(ctx, lim); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SavePolicy(ctx, store.Policy{ID: "pol_hide", Name: "hide", Document: `{"Statement":[{"Effect":"Deny","Action":["read","write"],"Resource":["app:secret","project:p2"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.AttachPolicy(ctx, "att_hide", "pol_hide", store.PrincipalTypeUser, lim.ID); err != nil {
		t.Fatal(err)
	}
	agentPlain := "layout-agent-secret"
	if err := h.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_agent", Name: "coder", TokenHash: hashToken(agentPlain),
		Abilities: []string{AbilityRead, AbilityWrite}, OwnerUserID: h.user.ID, AgentName: "coder"}); err != nil {
		t.Fatal(err)
	}
	own, viewer, limited := h.userSession(), accountOtherUser(t, h), sessionCookieForTest(t, h.rt, lim.ID)
	path := "/api/v1/projects/p1/canvas-layout"

	do := func(name, method, target, body string, c *http.Cookie, want int, has, hasNot string) {
		t.Helper()
		rec := h.send(method, target, body, "", c)
		got := rec.Body.String()
		if rec.Code != want || (has != "" && !strings.Contains(got, has)) || (hasNot != "" && strings.Contains(got, hasNot)) {
			t.Fatalf("%s: %s %s = %d %s, want %d %q without %q", name, method, target, rec.Code, got, want, has, hasNot)
		}
	}
	do("empty", http.MethodGet, path, "", own, 200, `"positions":{}`, "")
	do("unknown view", http.MethodGet, path+"?view=wall", "", own, 400, "", "")
	do("unknown project", http.MethodGet, "/api/v1/projects/nope/canvas-layout", "", own, 404, "", "")
	do("save", http.MethodPatch, path, `{"positions":{"app:web":{"x":10.04,"y":-20},"app:secret":{"x":1,"y":1},"app:ghost":{"x":1,"y":1}}}`, own, 200, `"app:web":{"x":10,"y":-20}`, "ghost")
	do("merge keeps others", http.MethodPatch, path, `{"positions":{"app:a0":{"x":3,"y":3}}}`, own, 200, `"app:secret"`, "")
	do("null removes", http.MethodPatch, path, `{"positions":{"app:a0":null}}`, own, 200, `"app:web"`, "app:a0")
	do("other project node dropped", http.MethodPatch, path, `{"positions":{"app:other":{"x":1,"y":1}}}`, own, 200, "", "app:other")
	do("out of bound", http.MethodPatch, path, `{"positions":{"app:web":{"x":1000.5,"y":0}}}`, own, 400, "", "")
	do("overflow number", http.MethodPatch, path, `{"positions":{"app:web":{"x":1e400,"y":0}}}`, own, 400, "", "")
	do("unknown field", http.MethodPatch, path, `{"positions":{"app:web":{"x":1,"y":0,"z":2}}}`, own, 400, "", "")
	do("bad id", http.MethodPatch, path, `{"positions":{"no spaces here":{"x":1,"y":0}}}`, own, 400, "", "")
	var many []string
	for i := range 10 {
		many = append(many, fmt.Sprintf(`"app:a%d":{"x":1,"y":1}`, i))
	}
	do("node cap", http.MethodPatch, path, `{"positions":{`+strings.Join(many, ",")+`}}`, own, 413, "", "")
	do("refused write kept the row", http.MethodGet, path, "", own, 200, `"app:web"`, "app:a9")

	// Own rows only: another user starts empty, a viewer never writes, a hidden app is never stored or confirmed.
	do("viewer reads own empty row", http.MethodGet, path, "", viewer, 200, `"positions":{}`, "")
	do("viewer cannot write", http.MethodPatch, path, `{"positions":{"app:web":{"x":1,"y":1}}}`, viewer, 403, "", "")
	do("limited saves, hidden dropped", http.MethodPatch, path, `{"positions":{"app:web":{"x":7,"y":7},"app:secret":{"x":1,"y":1}}}`, limited, 200, `"app:web":{"x":7,"y":7}`, "secret")
	do("closed project", http.MethodGet, "/api/v1/projects/p2/canvas-layout", "", limited, 404, "", "")
	do("owner row untouched", http.MethodGet, path, "", own, 200, `"app:web":{"x":10,"y":-20}`, "")
	if rec := gateDo(h.rt, http.MethodGet, path, agentPlain, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("agent read = %d %s", rec.Code, rec.Body.String())
	}
	if rec := gateDo(h.rt, http.MethodPatch, path, agentPlain, `{"positions":{"app:web":{"x":1,"y":1}}}`); rec.Code != http.StatusForbidden {
		t.Fatalf("agent write = %d %s", rec.Code, rec.Body.String())
	}

	do("reset", http.MethodDelete, path, "", own, 200, `"positions":{}`, "")
	do("gone after reset", http.MethodGet, path, "", own, 200, `"positions":{}`, "")
	actions := h.auditActions()
	for _, want := range []string{canvasLayoutEventUpdated, canvasLayoutEventReset} {
		if !slices.Contains(actions, want) {
			t.Fatalf("audit actions %v lack %s", actions, want)
		}
	}
}

// The cheap id set behind layout writes must match the full topology read, or saved cards would vanish.
func TestCanvasLayoutVisibleIDsMatchTopology(t *testing.T) {
	h := newCodeHarness(t, false)
	ctx := context.Background()
	if err := h.db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	svc := store.DesiredService{Name: "web", Image: "nginx:1", ProjectID: "p1", Domains: []string{"shop.example.com"},
		Env: map[string]string{"PAYMENTS_URL": "https://api.payments.example.org/v1"}}
	if err := h.db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if err := h.db.UpdateServiceProject(ctx, "web", "p1"); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "db", Engine: "postgres", Version: "16", ProjectID: "p1"}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.UpdateDatabaseProject(ctx, "db", "p1"); err != nil {
		t.Fatal(err)
	}
	own := h.userSession()
	rec := h.send(http.MethodGet, "/api/v1/projects/p1/topology?format=json", "", "", own)
	var graph struct {
		Nodes []struct {
			ID string `json:"id"`
		} `json:"nodes"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &graph) != nil || len(graph.Nodes) < 3 {
		t.Fatalf("topology = %d %s", rec.Code, rec.Body.String())
	}
	var want, parts []string
	for _, n := range graph.Nodes {
		want = append(want, n.ID)
		parts = append(parts, fmt.Sprintf("%q:{\"x\":1,\"y\":1}", n.ID))
	}
	rec = h.send(http.MethodPatch, "/api/v1/projects/p1/canvas-layout", `{"positions":{`+strings.Join(parts, ",")+`}}`, "", own)
	var saved canvasLayoutResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &saved) != nil {
		t.Fatalf("patch = %d %s", rec.Code, rec.Body.String())
	}
	var got []string
	for id := range saved.Positions {
		got = append(got, id)
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("layout ids %v, topology ids %v", got, want)
	}
}
