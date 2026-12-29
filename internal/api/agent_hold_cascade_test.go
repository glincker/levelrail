package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// heldRequestFor builds the agent request the way the gate does, through a mux that fills the pattern.
func heldRequestFor(pattern, target string) agentRequest {
	var req agentRequest
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, func(_ http.ResponseWriter, r *http.Request) { req = newAgentRequest(r, AbilityWrite) })
	method, _, _ := strings.Cut(pattern, " ")
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, target, nil))
	return req
}

func TestAgentHoldStateForEveryGatedDelete(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.SaveProject(ctx, store.Project{ID: "proj_s", Name: "s"}))
	must(db.SaveEnvironment(ctx, store.Environment{ID: "env_s", ProjectID: "proj_s", Name: "staging"}))
	// Tagged with the project's environment but filed under no project: the cascade still deletes it.
	must(db.SaveDesiredService(ctx, store.DesiredService{Name: "tagged", Image: "img:v1", Port: 3000}))
	must(db.SetServiceEnvironment(ctx, "tagged", "env_s"))
	must(db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", RootDir: "/srv/docs/a"}))

	for name, tc := range map[string]struct {
		pattern, target string
		change          func() error
		want            string
	}{
		"project": {
			pattern: "DELETE /api/v1/projects/{id}", target: "/api/v1/projects/proj_s", want: "tagged image",
			change: func() error {
				return db.SaveDesiredService(ctx, store.DesiredService{Name: "tagged", Image: "img:v2", Port: 3000})
			},
		},
		"environment": {
			pattern: deleteEnvPattern, target: "/api/v1/environments/env_s", want: "apps",
			change: func() error {
				if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "late", Image: "img:v1", Port: 3000}); err != nil {
					return err
				}
				return db.SetServiceEnvironment(ctx, "late", "env_s")
			},
		},
		"static promote": {
			pattern: staticPromotePattern, target: "/api/v1/static-sites/docs/deploys/dep_1/promote", want: "static site",
			change: func() error {
				return db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", RootDir: "/srv/docs/b"})
			},
		},
		"function rollback": {
			pattern: functionRollbackPattern, target: "/api/v1/functions/tagged/rollback", want: "image",
			change: func() error {
				return db.SaveDesiredService(ctx, store.DesiredService{Name: "tagged", Image: "img:v3", Port: 3000})
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := heldRequestFor(tc.pattern, tc.target)
			held, err := rt.agentHoldState(ctx, req)
			must(err)
			if held == "" {
				t.Fatal("no state for this hold")
			}
			must(tc.change())
			now, err := rt.currentHeldState(ctx, store.DeployApproval{ServiceName: req.ResourceName, HeldState: held})
			must(err)
			if got := heldStateMoved(held, now); !slices.Contains(got, tc.want) {
				t.Fatalf("moved = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestAgentHoldSubjectsForTemplateAndCandidate(t *testing.T) {
	got := heldSubjectsOf(heldRequestFor(deployTemplatePattern, "/api/v1/service-templates/ghost/deploy"), nil)
	if got.Template != "ghost" {
		t.Errorf("template subjects = %+v", got)
	}
	got = heldSubjectsOf(heldRequestFor(candidatePromotePattern, "/api/v1/apps/web/candidate/promote"), nil)
	if got.App != "web" || !got.Candidate {
		t.Errorf("candidate subjects = %+v", got)
	}
	got = heldSubjectsOf(heldRequestFor(deleteOrgPattern, "/api/v1/organizations/org_1"), nil)
	if got.Organization != "org_1" {
		t.Errorf("organization subjects = %+v", got)
	}
}

func TestReleasedDeletesStopBeforeTheFirstIrreversibleStep(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "solo", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	moved := store.WithWriteGuard(ctx, func(context.Context) error { return store.ErrHeldStateMoved })
	if _, err := rt.deleteApp(moved, "solo"); !errors.Is(err, store.ErrHeldStateMoved) {
		t.Fatalf("app delete = %v", err)
	}
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/databases/pg", nil).WithContext(moved)
	r.SetPathValue("name", "pg")
	w := httptest.NewRecorder()
	rt.handleDeleteDatabase(w, r)
	if w.Code != http.StatusConflict {
		t.Fatalf("database delete = %d %s, want 409", w.Code, w.Body.String())
	}
	if _, err := db.GetDesiredDatabase(ctx, "pg"); err != nil {
		t.Fatalf("database gone: %v", err)
	}
}
