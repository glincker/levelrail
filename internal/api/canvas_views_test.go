package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestCanvasViews(t *testing.T) {
	h := newCodeHarness(t, false)
	env := map[string]string{"LEVELRAIL_CANVAS_VIEWS_MAX_PER_PROJECT": "2", "LEVELRAIL_CANVAS_VIEWS_MAX_BYTES": "1024"}
	h.rt.runtimeSettings = runtimesettings.New(h.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	ctx := context.Background()
	for _, id := range []string{"p1", "p2"} {
		if err := h.db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
	}
	own := h.userSession()
	other := accountOtherUser(t, h)
	base := "/api/v1/projects/p1/canvas-views"
	body := func(name string) string {
		return `{"name":"` + name + `","camera":{"x":-120.5,"y":40,"zoom":0.8},"layers":["data","domains","data"],"show_empty":null,"map_mode":"locked","usage_mode":"cpu"}`
	}
	send := func(method, path, b string, c *http.Cookie) (int, string) {
		rec := h.send(method, path, b, "", c)
		return rec.Code, rec.Body.String()
	}
	expect := func(name string, got int, out string, want int, has string) {
		t.Helper()
		if got != want || !strings.Contains(out, has) {
			t.Fatalf("%s: got %d %s, want %d containing %q", name, got, out, want, has)
		}
	}

	c, out := send(http.MethodGet, base, "", own)
	expect("empty list", c, out, 200, `"views":[]`)
	c, _ = send(http.MethodGet, "/api/v1/projects/nope/canvas-views", "", own)
	expect("unknown project", c, "", 404, "")
	c, out = send(http.MethodPost, base, body("On call"), own)
	expect("create", c, out, 201, `"layers":["data","domains"]`)
	var created canvasViewResource
	if err := json.Unmarshal([]byte(out), &created); err != nil || !canvasViewIDRe.MatchString(created.ID) || created.Hash == "" {
		t.Fatalf("bad created view %s: %v", out, err)
	}
	c, out = send(http.MethodPost, base, body("on call"), own)
	expect("duplicate name", c, out, 409, "already exists")
	c, out = send(http.MethodPost, base, `{"name":"x","camera":{"x":0,"y":0,"zoom":1},"layers":["data"],"extra":1}`, own)
	expect("unknown field", c, out, 400, "")
	c, out = send(http.MethodPost, base, `{"name":"x","camera":{"x":0,"y":0,"zoom":1},"layers":["bogus"]}`, own)
	expect("bad layer", c, out, 400, "unknown layer")
	c, out = send(http.MethodPost, base, `{"name":"x","camera":{"x":0,"y":0,"zoom":99},"layers":["data"]}`, own)
	expect("bad zoom", c, out, 400, "camera")
	c, out = send(http.MethodPost, base, strings.Replace(body("y"), `"locked"`, `"zen"`, 1), own)
	expect("bad mode", c, out, 400, "mode")
	c, out = send(http.MethodPost, base, body("a\\nb"), own)
	expect("newline in name", c, out, 400, "name")
	c, out = send(http.MethodPost, base, strings.Replace(body("stale"), `"layers"`, `"base_hash":"deadbeef","layers"`, 1), own)
	expect("stale base hash on create", c, out, 409, "changed elsewhere")
	c, out = send(http.MethodPost, base, strings.Replace(body("Second"), `"layers"`, `"base_hash":"`+created.Hash+`","layers"`, 1), own)
	expect("create with fresh base hash", c, out, 201, `"name":"Second"`)
	c, out = send(http.MethodPost, base, body("Third"), own)
	expect("count cap", c, out, 409, "limit reached")

	c, out = send(http.MethodGet, base, "", other)
	expect("other user sees nothing", c, out, 200, `"views":[]`)
	c, out = send(http.MethodPost, base, body("Mine"), other)
	expect("read-only member cannot save", c, out, 403, "")
	c, out = send(http.MethodPatch, base+"/"+created.ID, `{"name":"Renamed"}`, other)
	expect("read-only user cannot patch", c, out, 403, "")
	writer := store.User{ID: "user_writer", Email: "writer@example.com", DisplayName: "Writer", Abilities: []string{AbilityRead, AbilityWrite}, CreatedAt: time.Now()}
	if err := h.db.CreateUser(ctx, writer); err != nil {
		t.Fatal(err)
	}
	wc := sessionCookieForTest(t, h.rt, writer.ID)
	c, out = send(http.MethodPatch, base+"/"+created.ID, `{"name":"Renamed"}`, wc)
	expect("writer cannot patch another user's view", c, out, 404, "")
	c, out = send(http.MethodDelete, base+"/"+created.ID, "", wc)
	expect("writer cannot delete another user's view", c, out, 404, "")
	c, out = send(http.MethodDelete, base+"/bad", "", own)
	expect("bad view id", c, out, 404, "")

	c, out = send(http.MethodPatch, base+"/"+created.ID, `{"name":"Renamed","camera":{"x":1,"y":2,"zoom":1.5},"base_hash":"deadbeef"}`, own)
	expect("stale patch", c, out, 409, "")
	c, out = send(http.MethodPatch, base+"/"+created.ID, `{"name":"Second"}`, own)
	expect("patch to taken name", c, out, 409, "already exists")
	c, out = send(http.MethodPatch, base+"/"+created.ID, `{"name":"Renamed","camera":{"x":1,"y":2,"zoom":1.5}}`, own)
	expect("patch", c, out, 200, `"name":"Renamed"`)
	c, out = send(http.MethodPatch, base+"/v_aaaaaaaaaa", `{"name":"Z"}`, own)
	expect("patch unknown", c, out, 404, "")

	c, out = send(http.MethodDelete, base+"/"+created.ID, "", own)
	expect("delete", c, out, 204, "")
	c, out = send(http.MethodDelete, base+"/"+created.ID, "", own)
	expect("delete again", c, out, 404, "")
	c, out = send(http.MethodPost, base, body("Third"), own)
	expect("cap frees after delete", c, out, 201, "")

	// A draft discard must leave saved views alone.
	c, _ = send(http.MethodDelete, "/api/v1/projects/p1/canvas-draft", "", own)
	expect("discard draft", c, "", 200, "")
	c, out = send(http.MethodGet, base, "", own)
	expect("views survive draft discard", c, out, 200, `"name":"Third"`)

	env["LEVELRAIL_CANVAS_VIEWS_MAX_PER_PROJECT"] = "20"
	big := strings.Repeat("n", 48)
	c, out = send(http.MethodPost, "/api/v1/projects/p2/canvas-views", strings.Replace(body(big), `"layers"`, `"pad":"`+strings.Repeat("p", 1100)+`","layers"`, 1), own)
	expect("oversized body", c, out, 413, "")
}
