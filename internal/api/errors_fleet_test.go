package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/errorcause"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

const fleetOutageTitle = "dial tcp db-orders-db:5432: connect: connection refused"

func seedFleetError(t *testing.T, tel *telemetry.DB, app, fp, title string, at time.Time) {
	t.Helper()
	if _, err := tel.WriteErrorEvent(context.Background(), telemetry.ErrorEvent{
		ResourceID: errorResourcePrefix + app, Fingerprint: fp, Title: title, Level: "error", TimestampNs: at.UnixNano(), Raw: "{}",
	}, 0); err != nil {
		t.Fatal(err)
	}
}

func serveFleet(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string, out any) int {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	if out != nil && rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("decode %s: %v", rec.Body, err)
		}
	}
	return rec.Code
}

// restrictedFleetUser may read and resolve everything except the denied resources.
func restrictedFleetUser(t *testing.T, rt *Router, db *store.DB, resources ...string) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	u := storeUserWithAbilitiesForTest(t, db, "narrow@example.com", []string{AbilityRead, AbilityWriteSensitive})
	for i, res := range resources {
		p := denyPolicy("deny", "*", res)
		p.ID = "pol_fleet_" + string(rune('a'+i))
		p.Name = p.ID
		if err := db.SavePolicy(ctx, p); err != nil {
			t.Fatal(err)
		}
		if err := db.AttachPolicy(ctx, "att_"+p.ID, p.ID, store.PrincipalTypeUser, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	return sessionCookieForTest(t, rt, u.ID)
}

func seedFleetApps(t *testing.T, db *store.DB, names ...string) {
	t.Helper()
	for _, n := range names {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: n, Image: "img:v1", Port: 8080}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFleetErrorsFilterByAccessBeforeTheLimit(t *testing.T) {
	rt, db, tel := newErrorRouter(t)
	loginTestSession(t, rt, db)
	seedFleetApps(t, db, "web", "worker", "hidden-1", "hidden-2", "hidden-3")
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "orders-db", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	seedFleetError(t, tel, "web", "a", fleetOutageTitle, now.Add(-10*time.Minute))
	seedFleetError(t, tel, "worker", "b", fleetOutageTitle, now.Add(-9*time.Minute))
	for _, app := range []string{"hidden-1", "hidden-2", "hidden-3"} {
		seedFleetError(t, tel, app, "h", fleetOutageTitle, now.Add(-time.Minute))
	}
	deny := []string{"app:hidden-1", "app:hidden-2", "app:hidden-3"}
	cookie := restrictedFleetUser(t, rt, db, deny...)

	var list errorFleetList
	if code := serveFleet(t, rt, cookie, http.MethodGet, "/api/v1/observability/errors?limit=2", "", &list); code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if len(list.Issues) != 2 || list.Truncated {
		t.Fatalf("list = %+v, want exactly the two visible errors", list)
	}
	var causes errorCauseList
	serveFleet(t, rt, cookie, http.MethodGet, "/api/v1/observability/errors/causes", "", &causes)
	if len(causes.Causes) != 1 || causes.Causes[0].Kind != errorcause.KindDependency || causes.Causes[0].Subject != "orders-db" ||
		strings.Join(causes.Causes[0].Apps, ",") != "web,worker" {
		t.Fatalf("causes = %+v", causes.Causes)
	}
}

func TestFleetErrorCausesHideAHiddenDatabase(t *testing.T) {
	rt, db, tel := newErrorRouter(t)
	loginTestSession(t, rt, db)
	seedFleetApps(t, db, "web", "worker")
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "orders-db", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	seedFleetError(t, tel, "web", "a", fleetOutageTitle, time.Now())
	seedFleetError(t, tel, "worker", "b", fleetOutageTitle, time.Now())
	cookie := restrictedFleetUser(t, rt, db, "database:orders-db")

	var causes errorCauseList
	if code := serveFleet(t, rt, cookie, http.MethodGet, "/api/v1/observability/errors/causes", "", &causes); code != http.StatusOK {
		t.Fatalf("causes = %d", code)
	}
	if len(causes.Causes) != 0 {
		t.Fatalf("causes = %+v, want none naming a hidden database", causes.Causes)
	}
}

func TestFleetErrorStatus(t *testing.T) {
	rt, db, tel := newErrorRouter(t)
	admin := loginTestSession(t, rt, db)
	seedFleetApps(t, db, "web", "hidden")
	ctx := context.Background()
	now := time.Now()
	seedFleetError(t, tel, "web", "open", "one", now)
	seedFleetError(t, tel, "web", "back", "two", now)
	seedFleetError(t, tel, "hidden", "h", "three", now)
	if err := tel.SetErrorIssueStatus(ctx, "service:web", "back", telemetry.ErrorStatusResolved); err != nil {
		t.Fatal(err)
	}
	// The caller planned on "resolved"; the error happened again before the click.
	seedFleetError(t, tel, "web", "back", "two", now.Add(time.Second))
	cookie := restrictedFleetUser(t, rt, db, "app:hidden")

	const path = "/api/v1/observability/errors/status"
	body := `{"status":"resolved","items":[{"app":"web","fingerprint":"open","seen":"open"},
		{"app":"web","fingerprint":"back","seen":"resolved","to":"ignored"},{"app":"hidden","fingerprint":"h","seen":"open"}]}`
	var res errorStatusResponse
	if code := serveFleet(t, rt, cookie, http.MethodPost, path, body, &res); code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var states []string
	for _, r := range res.Results {
		states = append(states, r.State)
	}
	if strings.Join(states, ",") != "done,changed,gone" || len(res.Undo) != 1 {
		t.Fatalf("results = %+v undo = %+v", res.Results, res.Undo)
	}
	for _, c := range []struct{ app, fp string }{{"web", "back"}, {"hidden", "h"}} {
		issue, _, err := tel.GetErrorIssue(ctx, errorResourcePrefix+c.app, c.fp)
		if err != nil || issue.Status != telemetry.ErrorStatusOpen {
			t.Errorf("%s/%s = %q %v, want it left open", c.app, c.fp, issue.Status, err)
		}
	}
	undo, _ := json.Marshal(errorStatusRequest{Items: res.Undo})
	serveFleet(t, rt, cookie, http.MethodPost, path, string(undo), &res)
	if len(res.Results) != 1 || res.Results[0].State != errorMoveDone {
		t.Fatalf("undo = %+v", res.Results)
	}

	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, e := range entries {
		if e.Path == "/api/v1/apps/web/errors/open" {
			rows++
			if e.ActorType != "session" || e.ActorID == "" || e.ActorName != "narrow@example.com" {
				t.Errorf("audit actor = %q %q %q", e.ActorType, e.ActorID, e.ActorName)
			}
		}
	}
	if rows != 2 {
		t.Errorf("audit rows for the changed error = %d, want 2", rows)
	}

	const plain = "fleet-agent-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bot", Name: "bot", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+plain)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("agent token = %d %s, want 403", rec.Code, rec.Body)
	}
	if code := serveFleet(t, rt, admin, http.MethodPost, path, `{"status":"resolved","items":[]}`, nil); code != http.StatusBadRequest {
		t.Errorf("empty items = %d, want 400", code)
	}
}

func TestFleetErrorRollbackOffer(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	for _, tc := range []struct {
		name, lastSource string
		offered          bool
	}{{"a normal deploy", store.DeployAttemptSourceManual, true}, {"after an automatic rollback", store.DeployAttemptSourceAutoRollback, false}} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, tel := newErrorRouter(t)
			cookie := loginTestSession(t, rt, db)
			seedFleetApps(t, db, "web")
			for i, source := range []string{store.DeployAttemptSourceManual, tc.lastSource} {
				done := now.Add(time.Duration(i-2) * time.Hour)
				if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep-" + source + string(rune('0'+i)), ServiceName: "web",
					Image: "web:" + string(rune('a'+i)), Source: source, Status: store.DeployAttemptStatusSucceeded, StartedAt: done, FinishedAt: &done}); err != nil {
					t.Fatal(err)
				}
			}
			seedFleetError(t, tel, "web", "a", "TypeError", now.Add(-55*time.Minute))
			var causes errorCauseList
			serveFleet(t, rt, cookie, http.MethodGet, "/api/v1/observability/errors/causes", "", &causes)
			if len(causes.Causes) != 1 || causes.Causes[0].Kind != errorcause.KindDeploy || (causes.Causes[0].Rollback != nil) != tc.offered {
				t.Fatalf("causes = %+v, want rollback offered %v", causes.Causes, tc.offered)
			}
		})
	}
}
