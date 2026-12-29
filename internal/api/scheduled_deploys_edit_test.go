package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduledDeployEdit(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	token := seedDeployOnlyToken(t, db)
	const base = "/api/v1/apps/web/scheduled-deploys/"
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodPatch, base + "sdep_1"}})

	later := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	seed := func(kind string, at time.Time) string {
		d, err := db.CreateScheduledDeploy(ctx, store.ScheduledDeploy{ServiceName: "web", Kind: kind, Image: "img:v2", RunAt: at,
			CreatedByType: store.PrincipalTypeUser, CreatedBy: "user_other", CreatedByName: "Olga"})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	id := seed(store.ScheduledDeployKindImage, time.Now().Add(time.Hour))
	due := seed(store.ScheduledDeployKindImage, time.Now().Add(-time.Second))
	promo := seed(store.ScheduledDeployKindPromote, later)
	canceled := seed(store.ScheduledDeployKindImage, later)
	if _, err := db.CancelScheduledDeploy(ctx, "web", canceled, time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, id, body string
		want           int
	}{
		{"nothing", id, `{}`, http.StatusBadRequest},
		{"both", id, `{"image":"a:1","ref":"main"}`, http.StatusBadRequest},
		{"bad image", id, `{"image":"Not Valid"}`, http.StatusBadRequest},
		{"past", id, `{"run_at":"2020-01-01T00:00:00Z"}`, http.StatusBadRequest},
		{"ref without git source", id, `{"ref":"main"}`, http.StatusBadRequest},
		{"unknown", "nope", `{"image":"a:1"}`, http.StatusNotFound},
		{"due", due, `{"image":"a:1"}`, http.StatusConflict},
		{"promotion", promo, `{"image":"a:1"}`, http.StatusConflict},
		{"canceled", canceled, `{"image":"a:1"}`, http.StatusConflict},
	} {
		if rec := serve(rt, bearerRequest(http.MethodPatch, base+tc.id, tc.body, token)); rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d (%s)", tc.name, rec.Code, tc.want, rec.Body.String())
		}
	}

	when := `"run_at":"` + later.Format(time.RFC3339) + `"`
	rec := serve(rt, bearerRequest(http.MethodPatch, base+id, `{`+when+`}`, token))
	kept, err := db.GetScheduledDeploy(ctx, "web", id)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), errCodeScheduleTargetRequired) || err != nil || kept.CreatedBy != "user_other" || kept.RunAt.Equal(later) {
		t.Fatalf("time only edit of someone else's deploy = %d %s, %+v, %v; want 409 and no change", rec.Code, rec.Body.String(), kept, err)
	}

	rec = serve(rt, bearerRequest(http.MethodPatch, base+id, `{`+when+`,"image":"img:v2"}`, token))
	var got scheduledDeployResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); rec.Code != http.StatusOK || err != nil || !got.RunAt.Equal(later) || got.Image != "img:v2" {
		t.Fatalf("time edit = %d %s, %v", rec.Code, rec.Body.String(), err)
	}
	d, err := db.GetScheduledDeploy(ctx, "web", id)
	if err != nil || d.CreatedByType != store.PrincipalTypeToken || d.CreatedBy != "tok_deploy" {
		t.Fatalf("requester = %+v, %v; want the editor", d, err)
	}
	events, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{appEventScheduledDeploy}, 1)
	if want := "was image img:v2 at " + kept.RunAt.Format(time.RFC3339) + ", scheduled by Olga"; err != nil || len(events) != 1 || !strings.Contains(events[0].Detail, want) {
		t.Errorf("event = %+v, %v; want it to name what was replaced (%s)", events, err, want)
	}

	version := func(at time.Time) string { return `"updated_at":"` + at.Format(time.RFC3339Nano) + `"` }
	if rec := serve(rt, bearerRequest(http.MethodPatch, base+id, `{"image":"img:v9",`+version(kept.UpdatedAt)+`}`, token)); rec.Code != http.StatusConflict {
		t.Errorf("edit of an old version = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if rec := serve(rt, bearerRequest(http.MethodPatch, base+id, `{`+when+`,`+version(got.UpdatedAt)+`}`, token)); rec.Code != http.StatusOK {
		t.Errorf("own time only edit of the current version = %d %s, want 200", rec.Code, rec.Body.String())
	}

	seedGitSourceForSchedule(t, db)
	rec = serve(rt, bearerRequest(http.MethodPatch, base+id, `{"ref":"main"}`, token))
	d, err = db.GetScheduledDeploy(ctx, "web", id)
	if rec.Code != http.StatusOK || err != nil || d.Kind != store.ScheduledDeployKindGit || d.Ref != "main" || d.Image != "" || !d.RunAt.Equal(later) {
		t.Fatalf("ref edit = %d, %+v, %v", rec.Code, d, err)
	}
}
