package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestFleetFormSubmissions_HidesOtherTeamsAndNeedsSensitiveRead(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	for _, app := range []string{appA, appB} {
		form := store.Form{ID: "form-" + app, AppName: app, Name: "contact", CreatedAt: time.Now()}
		if err := f.db.CreateForm(t.Context(), form); err != nil {
			t.Fatal(err)
		}
		for _, spam := range []bool{false, true} {
			if _, err := f.db.AddFormSubmission(t.Context(), store.FormSubmission{FormID: form.ID,
				Fields: map[string]string{"from": app}, Spam: spam, CreatedAt: time.Now()}, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	get := func(role string) fleetFormSubmissionsResponse {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[role], http.MethodGet, "/api/v1/apps-form-submissions", ""))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: fleet = %d: %s", role, rec.Code, rec.Body.String())
		}
		var got fleetFormSubmissionsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	owner := get(store.TeamRoleOwner)
	if len(owner.Submissions) != 1 || owner.Submissions[0].App != appA || owner.Submissions[0].Form != "contact" || owner.Denied {
		t.Fatalf("owner = %+v", owner)
	}
	viewer := get(store.TeamRoleViewer)
	if len(viewer.Submissions) != 0 || !viewer.Denied {
		t.Fatalf("viewer = %+v", viewer)
	}
}

func TestFleetFormSubmissions_SkipsAnUnreadableRowAndMarksTheApp(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	form := store.Form{ID: "form-a", AppName: appA, Name: "contact", CreatedAt: time.Now()}
	if err := f.db.CreateForm(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := f.db.AddFormSubmission(t.Context(), store.FormSubmission{FormID: form.ID,
			Fields: map[string]string{"k": "v"}, CreatedAt: time.Now()}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.db.ExecContext(t.Context(), `UPDATE form_submissions SET fields = 'x' WHERE id = (SELECT MIN(id) FROM form_submissions)`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleOwner], http.MethodGet, "/api/v1/apps-form-submissions", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("fleet = %d: %s", rec.Code, rec.Body.String())
	}
	var got fleetFormSubmissionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Submissions) != 1 || len(got.Unreadable) != 1 || got.Unreadable[0] != appA {
		t.Fatalf("fleet = %s", rec.Body.String())
	}
}
