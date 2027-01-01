package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func seedEnvSettings(t *testing.T, db *store.DB, app string, flags map[string]bool, writeOnly bool) {
	t.Helper()
	if err := db.SaveAppEnvSettings(t.Context(), store.AppEnvSettings{AppName: app, SensitiveOverrides: flags, SecretsWriteOnly: writeOnly}); err != nil {
		t.Fatal(err)
	}
}

func wantEnvSettings(t *testing.T, db *store.DB, app string, flags map[string]bool, writeOnly bool) {
	t.Helper()
	got, err := db.GetAppEnvSettings(t.Context(), app)
	if err != nil {
		t.Fatal(err)
	}
	same := len(got.SensitiveOverrides) == len(flags) && got.SecretsWriteOnly == writeOnly
	for k, v := range flags {
		have, ok := got.SensitiveOverrides[k]
		same = same && ok && have == v
	}
	if !same {
		t.Fatalf("%s settings = %v write-only %v, want %v write-only %v", app, got.SensitiveOverrides, got.SecretsWriteOnly, flags, writeOnly)
	}
}

func appNames(t *testing.T, db *store.DB) []string {
	t.Helper()
	all, err := db.ListDesiredServices(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(all))
	for _, s := range all {
		names = append(names, s.Name)
	}
	slices.Sort(names)
	return names
}

func TestRecentlyDeleted_RestoreKeepsEnvProtection(t *testing.T) {
	setup := func(t *testing.T) (*Router, *store.DB, func(method, path string) int) {
		rt, db := newTestRouter(t)
		cookie := loginTestSession(t, rt, db)
		if err := db.SaveDesiredService(t.Context(), store.DesiredService{Name: "web", Image: "img:1", Port: 80, Env: map[string]string{"MODE": "x"}}); err != nil {
			t.Fatal(err)
		}
		seedEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
		return rt, db, func(method, path string) int {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, `{"confirm":"web"}`))
			return rec.Code
		}
	}
	const app, restore = "/api/v1/apps/web", "/api/v1/recently-deleted/app/web/restore"

	t.Run("restored", func(t *testing.T) {
		_, db, do := setup(t)
		if code := do(http.MethodDelete, app); code != http.StatusNoContent {
			t.Fatalf("delete = %d", code)
		}
		if code := do(http.MethodPost, restore); code != http.StatusOK {
			t.Fatalf("restore = %d", code)
		}
		wantEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
	})
	t.Run("unreadable settings refuse the delete", func(t *testing.T) {
		rt, db, do := setup(t)
		rt.envProtect.settings = failingEnvSettings{rt.envProtect.settings}
		if code := do(http.MethodDelete, app); code != http.StatusInternalServerError {
			t.Fatalf("delete = %d, want 500", code)
		}
		wantEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
	})
	t.Run("unsavable settings fail the restore", func(t *testing.T) {
		rt, db, do := setup(t)
		if code := do(http.MethodDelete, app); code != http.StatusNoContent {
			t.Fatalf("delete = %d", code)
		}
		working := rt.envProtect.settings
		rt.envProtect.settings = unsavableEnvSettings{working}
		if code := do(http.MethodPost, restore); code != http.StatusInternalServerError {
			t.Fatalf("restore = %d, want 500", code)
		}
		if names := appNames(t, db); len(names) != 0 {
			t.Fatalf("apps after a failed restore = %v, want none", names)
		}
		rt.envProtect.settings = working
		if code := do(http.MethodPost, restore); code != http.StatusOK {
			t.Fatalf("second restore = %d, want the entry kept", code)
		}
		wantEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
	})
}

func TestProjectClone_EnvProtection(t *testing.T) {
	setup := func(t *testing.T) (*Router, *store.DB, func() *httptest.ResponseRecorder) {
		rt, db := newTestRouter(t)
		cookie := loginTestSession(t, rt, db)
		ctx := t.Context()
		if err := db.SaveProject(ctx, store.Project{ID: "proj_c", Name: "shop", CreatedAt: "2026-08-16T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80, Env: map[string]string{"MODE": projectCloneCanary, "PLAIN": "p"}}); err != nil {
			t.Fatal(err)
		}
		if err := db.UpdateServiceProject(ctx, "web", "proj_c"); err != nil {
			t.Fatal(err)
		}
		seedEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
		return rt, db, func() *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_c/clone", `{"name":"shop","include":{"env_vars":true,"domains":"none","settings":true}}`))
			return rec
		}
	}
	t.Run("carried", func(t *testing.T) {
		_, db, clone := setup(t)
		rec := clone()
		var plan projectClonePlan
		if err := json.Unmarshal(rec.Body.Bytes(), &plan); rec.Code != http.StatusCreated || err != nil {
			t.Fatalf("clone = %d %s", rec.Code, rec.Body)
		}
		if len(plan.SecretKeys) != 1 || plan.SecretKeys[0].Key != "MODE" {
			t.Errorf("secret keys = %+v, want MODE", plan.SecretKeys)
		}
		got, err := db.GetDesiredService(t.Context(), "web-copy")
		if err != nil {
			t.Fatal(err)
		}
		if got.Env["MODE"] != "" || got.Env["PLAIN"] != "p" {
			t.Errorf("env = %v, want PLAIN only", got.Env)
		}
		wantEnvSettings(t, db, "web-copy", map[string]bool{"MODE": true}, true)
	})
	for _, tt := range envSettingsFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, clone := setup(t)
			rt.envProtect.settings = tt.wrap(rt.envProtect.settings)
			if rec := clone(); rec.Code != http.StatusInternalServerError {
				t.Fatalf("clone = %d %s, want 500", rec.Code, rec.Body)
			}
			projects, err := db.ListProjects(t.Context())
			if names := appNames(t, db); err != nil || len(projects) != 1 || !slices.Equal(names, []string{"web"}) {
				t.Fatalf("left behind: apps %v, %d projects, err %v", names, len(projects), err)
			}
		})
	}
}

func TestDeployCandidate_EnvProtection(t *testing.T) {
	t.Run("carried", func(t *testing.T) {
		rt, db := newCandidateRouter(t)
		seedEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
		c := startReadyCandidate(t, rt, db)
		wantEnvSettings(t, db, c.ServiceName, map[string]bool{"MODE": true}, true)
	})
	for _, tt := range envSettingsFailures {
		t.Run(tt.name, func(t *testing.T) {
			rt, db := newCandidateRouter(t)
			seedEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
			before := appNames(t, db)
			rt.envProtect.settings = tt.wrap(rt.envProtect.settings)
			if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"nginx:2"}`); rec.Code < 500 {
				t.Fatalf("start = %d %s, want a failure", rec.Code, rec.Body)
			}
			if after := appNames(t, db); !slices.Equal(before, after) {
				t.Fatalf("apps = %v, want %v", after, before)
			}
		})
	}
}

func TestPreview_EnvProtection(t *testing.T) {
	kinds := []struct {
		name, copyName string
		deploy         func(context.Context, *Router, string) error
	}{
		{"single", "web-pr-7", func(ctx context.Context, rt *Router, dir string) error {
			_, _, err := rt.deployPreviewSingle(ctx, "web", "web-pr-7", store.GitSource{ServiceName: "web", BuildType: spec.BuildDockerfile}, dir, "sha7", "", previewEnvVars{PRNumber: 7, Branch: "feat"})
			return err
		}},
		{"multi", "web-pr-7-web", func(ctx context.Context, rt *Router, dir string) error {
			_, _, err := rt.deployPreviewMulti(ctx, "web", "web-pr-7", store.GitSource{Services: map[string]spec.Service{"web": {}}}, dir, "sha7", "", previewEnvVars{PRNumber: 7, Branch: "feat"})
			return err
		}},
	}
	for _, k := range kinds {
		t.Run(k.name+" carried and kept", func(t *testing.T) {
			rt, db, _, builder := setUpPreviewApp(t)
			seedEnvSettings(t, db, "web", map[string]bool{"MODE": true, "PLAIN": false}, true)
			saves := 0
			// Checked during the deploy: the copy can roll out before the other services are built.
			builder.onSaved = func(name string) {
				saves++
				wantEnvSettings(t, db, name, map[string]bool{"MODE": true, "PLAIN": false}, true)
			}
			if err := k.deploy(t.Context(), rt, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if builder.onSaved = nil; saves != 1 {
				t.Fatalf("saves seen = %d, want 1", saves)
			}
			wantEnvSettings(t, db, k.copyName, map[string]bool{"MODE": true, "PLAIN": false}, true)

			// A flag set on the preview itself outlives a redeploy.
			seedEnvSettings(t, db, k.copyName, map[string]bool{"PLAIN": true}, false)
			if err := k.deploy(t.Context(), rt, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			wantEnvSettings(t, db, k.copyName, map[string]bool{"MODE": true, "PLAIN": true}, true)
		})
		for _, tt := range envSettingsFailures {
			t.Run(k.name+" "+tt.name, func(t *testing.T) {
				rt, db, _, builder := setUpPreviewApp(t)
				seedEnvSettings(t, db, "web", map[string]bool{"MODE": true}, true)
				working := rt.envProtect.settings
				rt.envProtect.settings = tt.wrap(working)
				if err := k.deploy(t.Context(), rt, t.TempDir()); err == nil {
					t.Fatal("deploy succeeded, want the protection error")
				}
				if names := appNames(t, db); !slices.Equal(names, []string{"web"}) {
					t.Fatalf("apps = %v, want the new copy removed", names)
				}

				rt.envProtect.settings = working
				if err := k.deploy(t.Context(), rt, t.TempDir()); err != nil {
					t.Fatal(err)
				}
				rt.envProtect.settings = tt.wrap(working)
				calls := len(builder.calls)
				if err := k.deploy(t.Context(), rt, t.TempDir()); err == nil {
					t.Fatal("redeploy succeeded, want the protection error")
				}
				if len(builder.calls) != calls || !slices.Contains(appNames(t, db), k.copyName) {
					t.Fatalf("a refused redeploy must build nothing and keep the running copy: %v", appNames(t, db))
				}
			})
		}
	}
}

// Each path adds NEW and KEPT to the target, which already chose KEPT itself.
func TestPromotion_AddedKeysKeepSensitiveFlag(t *testing.T) {
	stagingEnv := map[string]string{"NEW": "n", "KEPT": "k", "PLAIN": "p"}
	seed := func(t *testing.T, db *store.DB, target string) {
		t.Helper()
		setAppImage(t, db, "web-staging", "levelrail/web:2", stagingEnv)
		seedEnvSettings(t, db, "web-staging", map[string]bool{"NEW": true, "KEPT": true}, false)
		seedEnvSettings(t, db, target, map[string]bool{"KEPT": false}, false)
	}
	clearSource := func(t *testing.T, db *store.DB) {
		t.Helper()
		seedEnvSettings(t, db, "web-staging", nil, false)
	}
	type prepared struct {
		rt     *Router
		db     *store.DB
		target string
		run    func() error
	}
	statusErr := func(rec *httptest.ResponseRecorder) error {
		if rec.Code >= 300 || strings.Contains(rec.Body.String(), `"failed"`) {
			return &deployApprovalDecisionError{rec.Code, rec.Body.String()}
		}
		return nil
	}
	paths := map[string]func(t *testing.T) prepared{
		"manual": func(t *testing.T) prepared {
			rt, db, c := scheduledPromotionRouter(t)
			seedPromotionFixture(t, db)
			seed(t, db, "web-prod")
			return prepared{rt, db, "web-prod", func() error {
				return statusErr(bulkPromoteRequest(t, rt, c, http.MethodPost, promoteStagingPath, `{"to":"env_prod","confirm":true,"include_env":true}`))
			}}
		},
		"bulk": func(t *testing.T) prepared {
			rt, db, c := scheduledPromotionRouter(t)
			seedBulkPromoteFixture(t, db)
			if err := db.SetEnvironmentProtected(t.Context(), "env_prod", false); err != nil {
				t.Fatal(err)
			}
			seed(t, db, "web-production")
			return prepared{rt, db, "web-production", func() error {
				return statusErr(bulkPromoteRequest(t, rt, c, http.MethodPost, "/api/v1/projects/proj_1/environments/promote", `{"from":"env_stg","to":"env_prod","confirm":true,"include_env":true}`))
			}}
		},
		"approval": func(t *testing.T) prepared {
			rt, db, c := scheduledPromotionRouter(t)
			seedPromotionFixture(t, db)
			if err := db.SetEnvironmentProtected(t.Context(), "env_prod", true); err != nil {
				t.Fatal(err)
			}
			seed(t, db, "web-prod")
			rec := bulkPromoteRequest(t, rt, c, http.MethodPost, promoteStagingPath, `{"to":"env_prod","confirm":true,"include_env":true}`)
			var res deployTriggerResult
			if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.PendingApproval == nil {
				t.Fatalf("promote = %d %s", rec.Code, rec.Body)
			}
			a, err := db.GetDeployApproval(t.Context(), res.PendingApproval.ID)
			if err != nil {
				t.Fatal(err)
			}
			clearSource(t, db)
			return prepared{rt, db, "web-prod", func() error {
				_, err := rt.applyClaimedApproval(t.Context(), a)
				return err
			}}
		},
		"scheduled": func(t *testing.T) prepared {
			rt, db, c := scheduledPromotionRouter(t)
			seedPromotionFixture(t, db)
			seed(t, db, "web-prod")
			d := scheduleStagingPromotion(t, rt, db, c, `,"include_env":true`)
			clearSource(t, db)
			return prepared{rt, db, "web-prod", func() error {
				_, err := rt.ExecuteScheduledDeploy(t.Context(), d)
				return err
			}}
		},
	}
	for name, prepare := range paths {
		t.Run(name, func(t *testing.T) {
			p := prepare(t)
			if err := p.run(); err != nil {
				t.Fatal(err)
			}
			got, err := p.db.GetDesiredService(t.Context(), p.target)
			if err != nil || got.Env["NEW"] != "n" || got.Env["PLAIN"] != "p" {
				t.Fatalf("env not promoted: %v, %v", got, err)
			}
			wantEnvSettings(t, p.db, p.target, map[string]bool{"NEW": true, "KEPT": false}, false)
		})
		for _, tt := range envSettingsFailures {
			t.Run(name+" "+tt.name, func(t *testing.T) {
				p := prepare(t)
				p.rt.envProtect.settings = tt.wrap(p.rt.envProtect.settings)
				if err := p.run(); err == nil {
					t.Error("promotion succeeded, want an error")
				}
				got, err := p.db.GetDesiredService(t.Context(), p.target)
				if err != nil || len(got.Env) != 0 || got.Image != "levelrail/web:1" {
					t.Fatalf("target changed: %+v, %v", got, err)
				}
			})
		}
	}
}

// Snapshots stored before flags were recorded keep every added key hidden.
func TestPromoteEnvSnapshot_WithoutFlagsIsSensitive(t *testing.T) {
	target := store.DesiredService{Env: map[string]string{"OLD": "o"}}
	added, sensitive, err := applyPromoteEnvSnapshot(&target, `{"added":{"NEW":"n","OLD":"x"}}`)
	if err != nil || !slices.Equal(added, []string{"NEW"}) || !slices.Equal(sensitive, []string{"NEW"}) {
		t.Fatalf("added = %v, sensitive = %v, err = %v", added, sensitive, err)
	}
}

type slowEnvSettings struct{ appEnvSettingsStore }

func (s slowEnvSettings) GetAppEnvSettings(ctx context.Context, name string) (store.AppEnvSettings, error) {
	got, err := s.appEnvSettingsStore.GetAppEnvSettings(ctx, name)
	time.Sleep(5 * time.Millisecond)
	return got, err
}

func TestMergeEnvSettings_ConcurrentMergesKeepEveryKey(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	seedApp(t, db, "merge-app")
	rt := NewRouter(discardLogger(), testBrand(), db)
	rt.envProtect.settings = slowEnvSettings{rt.envProtect.settings}
	ctx := context.Background()
	const n = 8
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			src := &store.AppEnvSettings{SensitiveOverrides: map[string]bool{"K" + strconv.Itoa(i): true}}
			if err := rt.mergeEnvSettings(ctx, "merge-app", src); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got, err := db.GetAppEnvSettings(ctx, "merge-app")
	if err != nil || len(got.SensitiveOverrides) != n {
		t.Fatalf("overrides = %v, %v, want %d keys", got.SensitiveOverrides, err, n)
	}
}

func TestLoosenedKeys_EmptyValueCounts(t *testing.T) {
	t.Parallel()
	env := map[string]string{"A": ""}
	for name, next := range map[string]map[string]bool{"cleared": {}, "set false": {"A": false}} {
		if got := loosenedKeys(env, map[string]bool{"A": true}, next); !slices.Equal(got, []string{"A"}) {
			t.Errorf("%s: loosened = %v, want [A]", name, got)
		}
	}
	if got := loosenedKeys(env, map[string]bool{"A": true}, map[string]bool{"A": true}); len(got) != 0 {
		t.Errorf("unchanged: loosened = %v, want none", got)
	}
}
