package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestProjectGroupsAPI(t *testing.T) {
	h := newCodeHarness(t, false)
	env := map[string]string{"LEVELRAIL_PROJECT_GROUPS_MAX": "2", "LEVELRAIL_PROJECT_GROUP_NAME_MAX_LENGTH": "8"}
	h.rt.runtimeSettings = runtimesettings.New(h.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, id := range []string{"p1", "p2"} {
		if err := h.db.SaveProject(ctx, store.Project{ID: id, Name: id, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	for name, project := range map[string]string{"web": "p1", "secret": "p1", "a1": "p1", "a2": "p1", "other": "p2"} {
		if err := h.db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", ProjectID: project}); err != nil {
			t.Fatal(err)
		}
		if err := h.db.UpdateServiceProject(ctx, name, project); err != nil {
			t.Fatal(err)
		}
	}
	// A writer who may not see or touch the app named secret.
	lim := store.User{ID: "user_lim", Email: "lim@example.com", DisplayName: "Lim", Abilities: []string{AbilityRead, AbilityWrite}, CreatedAt: time.Now()}
	if err := h.db.CreateUser(ctx, lim); err != nil {
		t.Fatal(err)
	}
	if err := h.db.SavePolicy(ctx, store.Policy{ID: "pol_hide", Name: "hide", Document: `{"Statement":[{"Effect":"Deny","Action":["read","write"],"Resource":["app:secret"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.AttachPolicy(ctx, "att_hide", "pol_hide", store.PrincipalTypeUser, lim.ID); err != nil {
		t.Fatal(err)
	}
	own, viewer, limited := h.userSession(), accountOtherUser(t, h), sessionCookieForTest(t, h.rt, lim.ID)
	base := "/api/v1/projects/p1/groups"

	do := func(name, method, path, body string, c *http.Cookie, want int, has string) string {
		t.Helper()
		rec := h.send(method, path, body, "", c)
		if rec.Code != want || (has != "" && !strings.Contains(rec.Body.String(), has)) {
			t.Fatalf("%s: %s %s = %d %s, want %d %q", name, method, path, rec.Code, rec.Body.String(), want, has)
		}
		return rec.Body.String()
	}
	body := do("create", http.MethodPost, base, `{"name":"Pay"}`, own, 201, `"position":0`)
	gid := body[strings.Index(body, `"id":"`)+6:]
	gid = gid[:strings.Index(gid, `"`)]
	do("second", http.MethodPost, base, `{"name":"Ops"}`, own, 201, `"position":1`)
	do("duplicate", http.MethodPost, base, `{"name":"Pay"}`, own, 409, "")
	do("limit", http.MethodPost, base, `{"name":"More"}`, own, 409, "most groups")
	do("too long", http.MethodPost, "/api/v1/projects/p2/groups", `{"name":"Muchtoolong"}`, own, 400, "")
	do("blank", http.MethodPost, "/api/v1/projects/p2/groups", `{"name":"  "}`, own, 400, "")
	do("unknown field", http.MethodPost, "/api/v1/projects/p2/groups", `{"name":"a","x":1}`, own, 400, "")
	do("unknown project", http.MethodGet, "/api/v1/projects/nope/groups", "", own, 404, "")
	do("viewer cannot write", http.MethodPost, base, `{"name":"V"}`, viewer, 403, "")
	do("viewer reads", http.MethodGet, base, "", viewer, 200, `"Pay"`)

	members := base + "/" + gid + "/members"
	do("assign", http.MethodPut, members, `{"members":[{"kind":"app","name":"web"},{"kind":"app","name":"secret"}]}`, own, 200, `"secret"`)
	do("cross project", http.MethodPut, members, `{"members":[{"kind":"app","name":"other"}]}`, own, 422, "")
	do("cross project group", http.MethodPut, "/api/v1/projects/p2/groups/"+gid+"/members", `{"members":[]}`, own, 404, "")
	do("duplicate member", http.MethodPut, members, `{"members":[{"kind":"app","name":"web"},{"kind":"app","name":"web"}]}`, own, 400, "")
	do("bad kind", http.MethodPut, members, `{"members":[{"kind":"node","name":"web"}]}`, own, 400, "")

	if got := do("hidden filtered", http.MethodGet, base, "", limited, 200, `"web"`); strings.Contains(got, "secret") {
		t.Fatalf("hidden member leaked: %s", got)
	}
	do("hidden write refused", http.MethodPut, members, `{"members":[{"kind":"app","name":"secret"}]}`, limited, 422, "")
	// The limited writer drops web; the hidden member stays filed.
	do("limited replace", http.MethodPut, members, `{"members":[]}`, limited, 200, `"members":[]`)
	do("hidden kept", http.MethodGet, base, "", own, 200, `"name":"secret"`)

	// The refusal must not reveal that the caller cannot see some members.
	if got := do("hidden member blocks delete", http.MethodDelete, base+"/"+gid, "", limited, 409, "cannot be deleted"); strings.Contains(got, "members") {
		t.Fatalf("delete refusal reveals hidden members: %s", got)
	}
	do("case duplicate", http.MethodPost, "/api/v1/projects/p2/groups", `{"name":"Pay"}`, own, 201, "")
	do("case duplicate again", http.MethodPost, "/api/v1/projects/p2/groups", `{"name":"pAY"}`, own, 409, "already exists")
	// The kept hidden member returns to its old slot (index 1) instead of the end.
	do("order seed", http.MethodPut, members, `{"members":[{"kind":"app","name":"a1"},{"kind":"app","name":"secret"},{"kind":"app","name":"a2"}]}`, own, 200, "")
	got := do("order kept", http.MethodPut, members, `{"members":[{"kind":"app","name":"a2"},{"kind":"app","name":"a1"}]}`, limited, 200, "")
	if strings.Contains(got, "secret") {
		t.Fatalf("hidden member leaked: %s", got)
	}
	if list := do("order read", http.MethodGet, base, "", own, 200, ""); strings.Index(list, `"a2"`) > strings.Index(list, `"secret"`) || strings.Index(list, `"secret"`) > strings.Index(list, `"a1"`) {
		t.Fatalf("kept member moved: %s", list)
	}
	// The cap sees the request only: a full visible list succeeds with a hidden member kept, so no probe is possible.
	env["LEVELRAIL_PROJECT_GROUP_MEMBERS_MAX"] = "3"
	do("cap ignores hidden", http.MethodPut, members, `{"members":[{"kind":"app","name":"a1"},{"kind":"app","name":"a2"},{"kind":"app","name":"web"}]}`, limited, 200, "")
	do("cap on request", http.MethodPut, members, `{"members":[{"kind":"app","name":"a1"},{"kind":"app","name":"a2"},{"kind":"app","name":"web"},{"kind":"app","name":"other"}]}`, limited, 400, "too many")

	do("move", http.MethodPatch, base+"/"+gid, `{"position":5}`, own, 200, `"position":1`)
	do("rename", http.MethodPatch, base+"/"+gid, `{"name":"Money"}`, own, 200, `"Money"`)
	do("empty patch", http.MethodPatch, base+"/"+gid, `{}`, own, 400, "")
	do("delete", http.MethodDelete, base+"/"+gid, "", own, 204, "")
	do("gone", http.MethodDelete, base+"/"+gid, "", own, 404, "")
	if _, err := h.db.GetDesiredService(ctx, "secret"); err != nil {
		t.Fatalf("delete group removed the app: %v", err)
	}
}

func TestGuestProjectGroups_FollowGrantedEnvironments(t *testing.T) {
	rt, db, cookie, guestID := guestProjectFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	for _, p := range []string{"p_open", "p_closed"} {
		if _, err := db.CreateProjectGroup(ctx, p, "grp_"+p, "G", now, 10); err != nil {
			t.Fatal(err)
		}
	}
	send := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	for _, p := range []string{"p_open", "p_closed"} {
		if rec := send(http.MethodGet, "/api/v1/projects/"+p+"/groups", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("no grants: groups of %s = %d %s, want 404", p, rec.Code, rec.Body.String())
		}
	}
	if err := db.SetUserEnvironmentGrants(ctx, guestID, []string{"env_open"}); err != nil {
		t.Fatal(err)
	}
	if rec := send(http.MethodGet, "/api/v1/projects/p_open/groups", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "grp_p_open") {
		t.Fatalf("granted groups = %d %s", rec.Code, rec.Body.String())
	}
	if rec := send(http.MethodGet, "/api/v1/projects/p_closed/groups", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("other groups = %d, want 404", rec.Code)
	}
	if rec := send(http.MethodPost, "/api/v1/projects/p_open/groups", `{"name":"New"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("guest POST group = %d %s, want 403", rec.Code, rec.Body.String())
	}
}
