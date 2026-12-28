package api

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type brokenEnvironments struct{ EnvironmentStore }

func (brokenEnvironments) GetEnvironment(context.Context, string) (store.Environment, error) {
	return store.Environment{}, errors.New("unreadable")
}

func TestScheduledDeployEditWhereApprovalIsNeeded(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	token := seedDeployOnlyToken(t, db)
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env_prod", ProjectID: "proj_1", Name: "production", Protected: true, CreatedAt: "2026-08-20T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env_prod"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	seed := func(creatorType, creator string) string {
		d, err := db.CreateScheduledDeploy(ctx, store.ScheduledDeploy{ServiceName: "web", Kind: store.ScheduledDeployKindImage, Image: "img:v2",
			RunAt: time.Now().Add(time.Hour), CreatedByType: creatorType, CreatedBy: creator})
		if err != nil {
			t.Fatal(err)
		}
		return d.ID
	}
	own, theirs := seed(store.PrincipalTypeToken, "tok_deploy"), seed(store.PrincipalTypeUser, "user_other")
	later := time.Now().Add(3 * time.Hour).UTC().Truncate(time.Second)
	when := `"run_at":"` + later.Format(time.RFC3339) + `"`
	patch := func(id, body string) int {
		return serve(rt, bearerRequest(http.MethodPatch, "/api/v1/apps/web/scheduled-deploys/"+id, body, token)).Code
	}

	for _, tc := range []struct{ name, id, body string }{
		{"new image", own, `{"image":"img:v3"}`},
		{"switch to ref", own, `{"ref":"main"}`},
		{"resend by another requester", theirs, `{` + when + `,"image":"img:v2"}`},
		{"time only by another requester", theirs, `{` + when + `}`},
	} {
		if code := patch(tc.id, tc.body); code != http.StatusConflict {
			t.Errorf("%s: status = %d, want 409", tc.name, code)
		}
		d, err := db.GetScheduledDeploy(ctx, "web", tc.id)
		if err != nil || d.Image != "img:v2" || d.RunAt.Equal(later) {
			t.Errorf("%s: deploy changed: %+v, %v", tc.name, d, err)
		}
	}
	if code := patch(own, `{`+when+`}`); code != http.StatusOK {
		t.Errorf("own time only edit = %d, want 200", code)
	}

	rt.environments = brokenEnvironments{rt.environments}
	if code := patch(own, `{"image":"img:v3"}`); code != http.StatusInternalServerError {
		t.Errorf("unreadable protection = %d, want 500", code)
	}
	if d, err := db.GetScheduledDeploy(ctx, "web", own); err != nil || d.Image != "img:v2" {
		t.Errorf("deploy changed: %+v, %v", d, err)
	}
}
