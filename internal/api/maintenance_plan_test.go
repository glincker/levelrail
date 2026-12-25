package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type maintenanceFixture struct {
	rt     *Router
	db     *store.DB
	adb    *alerting.DB
	root   *http.Cookie
	member *http.Cookie
}

// newMaintenanceFixture has apps web and api. The member may write everything except api.
func newMaintenanceFixture(t *testing.T) maintenanceFixture {
	t.Helper()
	rt, db, adb, root := newNoiseRouter(t)
	rt.SetScheduledMaintenance(db)
	for _, name := range []string{"web", "api"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: name, Image: "img:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	u := storeUserWithAbilitiesForTest(t, db, "member@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	attachTestPolicy(t, db, "deny-api", "Deny", AbilityWrite, "app:api", store.PrincipalTypeUser, u.ID)
	return maintenanceFixture{rt, db, adb, root, sessionCookieForTest(t, rt, u.ID)}
}

func maintenanceBody(scope, target string, silence bool) string {
	now := time.Now().UTC()
	return fmt.Sprintf(`{"title":"Upgrade","scope":%q,"target":%q,"starts_at":%q,"ends_at":%q,"silence_alerts":%t}`,
		scope, target, now.Add(-time.Minute).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339), silence)
}

func (f maintenanceFixture) createForApp(t *testing.T, target string, silence bool) scheduledMaintenanceResource {
	t.Helper()
	rec := apiDo(t, f.rt, f.root, http.MethodPost, "/api/v1/scheduled-maintenance", maintenanceBody("app", target, silence))
	var res scheduledMaintenanceResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s (%v)", rec.Code, rec.Body, err)
	}
	return res
}

func (f maintenanceFixture) active(t *testing.T) []alerting.Silence {
	t.Helper()
	list, err := f.adb.ListActiveSilences(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestMaintenanceSilence_NeedsWriteOnTheTarget(t *testing.T) {
	f := newMaintenanceFixture(t)
	tests := []struct {
		name          string
		cookie        *http.Cookie
		scope, target string
		silence       bool
		want          int
	}{
		{"own app", f.member, "app", "web", true, http.StatusCreated},
		{"denied app", f.member, "app", "api", true, http.StatusNotFound},
		{"everything as a member", f.member, "all", "", true, http.StatusForbidden},
		{"everything without a silence", f.member, "all", "", false, http.StatusCreated},
		{"unknown app", f.root, "app", "ghost", true, http.StatusNotFound},
		{"unknown project", f.root, "project", "ghost", true, http.StatusNotFound},
		{"everything as root", f.root, "all", "", true, http.StatusCreated},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := len(f.active(t))
			rec := apiDo(t, f.rt, tt.cookie, http.MethodPost, "/api/v1/scheduled-maintenance", maintenanceBody(tt.scope, tt.target, tt.silence))
			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
			want := before
			if tt.silence && tt.want == http.StatusCreated {
				want++
			}
			if got := len(f.active(t)); got != want {
				t.Fatalf("active silences = %d, want %d", got, want)
			}
		})
	}
}

func TestMaintenanceExtendAndEnd(t *testing.T) {
	f := newMaintenanceFixture(t)
	win := f.createForApp(t, "api", true)
	path := "/api/v1/scheduled-maintenance/" + win.ID
	later := win.EndsAt.Add(time.Hour)
	body := fmt.Sprintf(`{"ends_at":%q}`, later.Format(time.RFC3339Nano))

	if rec := apiDo(t, f.rt, f.member, http.MethodPatch, path, body); rec.Code != http.StatusForbidden {
		t.Fatalf("denied member extended: %d", rec.Code)
	}
	if rec := apiDo(t, f.rt, f.member, http.MethodPost, path+"/end", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("denied member ended: %d", rec.Code)
	}
	if rec := apiDo(t, f.rt, f.root, http.MethodPatch, path, body); rec.Code != http.StatusOK {
		t.Fatalf("extend = %d %s", rec.Code, rec.Body)
	}
	if got := f.active(t); len(got) != 1 || !got[0].EndsAt.Equal(later) {
		t.Fatalf("silence did not follow the new end: %+v", got)
	}

	rec := apiDo(t, f.rt, f.root, http.MethodPost, path+"/end", `{"notify":true}`)
	var ended changedMaintenanceResource
	_ = json.Unmarshal(rec.Body.Bytes(), &ended)
	if rec.Code != http.StatusOK || ended.State != "ended" || ended.Notice != maintenanceNoticeNoChannels {
		t.Fatalf("end = %d %+v", rec.Code, ended)
	}
	if got := f.active(t); len(got) != 0 {
		t.Fatalf("still muted after the end: %+v", got)
	}
	// The status page keeps 14 days of ended windows from the same rows.
	windows, err := f.db.ListMaintenanceWindows(context.Background(), time.Now().Add(-24*time.Hour))
	if err != nil || len(windows) != 1 || windows[0].ID != win.ID {
		t.Fatalf("ended window left the history: %+v %v", windows, err)
	}
	if rec := apiDo(t, f.rt, f.root, http.MethodPatch, path, body); rec.Code != http.StatusConflict {
		t.Fatalf("ended window changed: %d", rec.Code)
	}
}

func TestMaintenanceChange_RefusesDomainWindow(t *testing.T) {
	f := newMaintenanceFixture(t)
	twoDomainApp(t, f.db)
	rec := apiDo(t, f.rt, f.root, http.MethodPut, "/api/v1/apps/web/domains/a.example.com/maintenance", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body)
	}
	windows, err := f.db.ListMaintenanceWindows(context.Background(), time.Now())
	if err != nil || len(windows) != 1 {
		t.Fatalf("windows = %+v %v", windows, err)
	}
	path := "/api/v1/scheduled-maintenance/" + windows[0].ID
	for method, target := range map[string]string{http.MethodPatch: path, http.MethodPost: path + "/end"} {
		rec := apiDo(t, f.rt, f.root, method, target, `{"title":"x"}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "a.example.com") {
			t.Errorf("%s = %d %s", method, rec.Code, rec.Body)
		}
	}
	if rec := apiDo(t, f.rt, f.root, http.MethodDelete, path, ""); rec.Code != http.StatusNoContent {
		t.Errorf("domain window must stay deletable: %d %s", rec.Code, rec.Body)
	}
}

// endedMeanwhile ends the window right after a handler read it.
type endedMeanwhile struct{ *store.DB }

func (s endedMeanwhile) GetMaintenanceWindow(ctx context.Context, id string) (store.MaintenanceWindow, error) {
	win, err := s.DB.GetMaintenanceWindow(ctx, id)
	if err != nil {
		return win, err
	}
	over, now := win, time.Now().UTC()
	over.EndsAt = now.Add(time.Minute)
	if saved, err := s.ChangeMaintenanceWindow(ctx, over, win.EndsAt, now); err != nil || !saved {
		return win, fmt.Errorf("concurrent change: saved=%t err=%w", saved, err)
	}
	return win, nil
}

func TestMaintenanceChange_StaleChangeDoesNotUndoAnEarlierEnd(t *testing.T) {
	f := newMaintenanceFixture(t)
	win := f.createForApp(t, "web", false)
	f.rt.SetScheduledMaintenance(endedMeanwhile{f.db})
	body := fmt.Sprintf(`{"ends_at":%q}`, win.EndsAt.Add(time.Hour).Format(time.RFC3339Nano))
	if rec := apiDo(t, f.rt, f.root, http.MethodPatch, "/api/v1/scheduled-maintenance/"+win.ID, body); rec.Code != http.StatusConflict {
		t.Fatalf("stale change = %d %s, want 409", rec.Code, rec.Body)
	}
	got, err := f.db.GetMaintenanceWindow(context.Background(), win.ID)
	if err != nil || !got.EndsAt.Before(win.EndsAt) {
		t.Fatalf("earlier end was undone: %v %v", got.EndsAt, err)
	}
}

func TestMaintenanceDelete_NeedsWriteOnTheTarget(t *testing.T) {
	f := newMaintenanceFixture(t)
	for target, want := range map[string]int{"api": http.StatusForbidden, "web": http.StatusNoContent} {
		win := f.createForApp(t, target, true)
		if rec := apiDo(t, f.rt, f.member, http.MethodDelete, "/api/v1/scheduled-maintenance/"+win.ID, ""); rec.Code != want {
			t.Errorf("member deletes window of %s = %d, want %d", target, rec.Code, want)
		}
	}
	if got := f.active(t); len(got) != 1 {
		t.Fatalf("active silences = %+v, want only the one of api", got)
	}
}

func TestMaintenanceDeleteLiftsSilence(t *testing.T) {
	f := newMaintenanceFixture(t)
	win := f.createForApp(t, "web", true)
	if rec := apiDo(t, f.rt, f.root, http.MethodDelete, "/api/v1/scheduled-maintenance/"+win.ID, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d", rec.Code)
	}
	if got := f.active(t); len(got) != 0 {
		t.Fatalf("still muted: %+v", got)
	}
}

func TestMaintenancePlan(t *testing.T) {
	f := newMaintenanceFixture(t)
	for _, name := range []string{"web", "api"} {
		if err := f.db.SaveScheduledTask(context.Background(), store.ScheduledTask{ID: "task-" + name, ServiceName: name, Name: "sync it",
			Schedule: "*/5 * * * *", Command: []string{"true"}, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	rec := apiDo(t, f.rt, f.root, http.MethodPost, "/api/v1/scheduled-maintenance/plan", maintenanceBody("app", "web", false))
	var plan maintenancePlanResource
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body)
	}
	if !slices.Equal(plan.Apps, []string{"web"}) || !plan.SilenceAllowed || len(plan.Quiet) == 0 || len(plan.StillFiring) == 0 || len(plan.SharedFiring) == 0 {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Scheduled) == 0 {
		t.Fatal("the job inside the window is missing")
	}
	for _, e := range plan.Scheduled {
		if e.Targets[0] != "web" || e.Command != "levelrail-cli jobs pause web 'sync it'" {
			t.Fatalf("entry = %+v", e)
		}
	}
	if len(f.active(t)) != 0 {
		t.Fatal("planning muted alerts")
	}
	rec = apiDo(t, f.rt, f.member, http.MethodPost, "/api/v1/scheduled-maintenance/plan", maintenanceBody("all", "", false))
	_ = json.Unmarshal(rec.Body.Bytes(), &plan)
	if rec.Code != http.StatusOK || plan.SilenceAllowed {
		t.Fatalf("member plan = %d, silence allowed %v", rec.Code, plan.SilenceAllowed)
	}
}

func TestMaintenanceTarget_AgentIsNeverRoot(t *testing.T) {
	f := newMaintenanceFixture(t)
	ctx := context.Background()
	if err := f.db.UpdateAIControlSettings(ctx, "operate", []string{"dev"}, "test"); err != nil {
		t.Fatal(err)
	}
	for app, env := range map[string]string{"web": "env_dev", "api": "env_production"} {
		if err := f.db.SetServiceEnvironment(ctx, app, env); err != nil {
			t.Fatal(err)
		}
	}
	all := []string{AbilityRead, AbilityWrite, AbilityWriteSensitive, AbilityRoot}
	owner := storeUserWithAbilitiesForTest(t, f.db, "agent-owner@example.com", all)
	may := func(agent, scope, target string) bool {
		t.Helper()
		token := "token-" + agent
		r := httptest.NewRequest(http.MethodPost, "/api/v1/scheduled-maintenance", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		r = r.WithContext(withAgentName(r.Context(), agent))
		ok, err := f.rt.mayTouchWindowTarget(r, scope, target)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, agent := range []string{"", "bot"} {
		if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok_" + agent, Name: "t" + agent, AgentName: agent, TokenHash: hashToken("token-" + agent),
			Abilities: all, OwnerUserID: owner.ID, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if !may("", store.MaintenanceScopeAll, "") || !may("", store.MaintenanceScopeApp, "api") {
		t.Error("a root token of a person was refused")
	}
	if !may("bot", store.MaintenanceScopeApp, "web") {
		t.Error("an agent was refused for an app in an environment it may change")
	}
	if may("bot", store.MaintenanceScopeAll, "") || may("bot", store.MaintenanceScopeApp, "api") {
		t.Error("an agent with a root token got past its own limits")
	}
}
