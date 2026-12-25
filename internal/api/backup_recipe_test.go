package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/store"
)

const (
	recipeTestVolume = "nextcloud_data"
	recipeTestPolicy = "/api/v1/apps/cloud/volumes/" + recipeTestVolume + "/backup-policy"
)

func seedRecipeApp(t *testing.T, db *store.DB) {
	t.Helper()
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "cloud", Image: "nextcloud:29.0.4-apache", TemplateID: "nextcloud",
		Volumes: []store.ServiceVolume{{Name: "app-cloud-" + recipeTestVolume, ContainerPath: "/var/www/html"}},
	}); err != nil {
		t.Fatal(err)
	}
}

// Every catalog recipe must be savable through the policy route as it stands.
func TestBackupRecipes_PassPolicyValidation(t *testing.T) {
	for _, tpl := range catalog.Templates() {
		f, err := compose.Parse([]byte(tpl.Compose))
		if err != nil {
			t.Fatalf("%s: %v", tpl.ID, err)
		}
		for _, svc := range f.Services {
			for _, v := range svc.Volumes {
				rec, ok := catalog.BackupRecipeFor(tpl.ID, v.Name)
				if !ok {
					continue
				}
				paths := []string{}
				for _, e := range rec.Excludes {
					paths = append(paths, e.Path)
				}
				if got, err := backup.NormalizeExcludes(paths); err != nil || !slices.Equal(got, paths) {
					t.Errorf("%s/%s excludes = %v, %v", tpl.ID, v.Name, got, err)
				}
				if rec.SqlitePath != "" {
					if err := backup.ValidateSqlitePath(rec.SqlitePath); err != nil {
						t.Errorf("%s/%s: %v", tpl.ID, v.Name, err)
					}
				}
				if len(rec.PreHook) > maxHookLength || len(rec.PostHook) > maxHookLength {
					t.Errorf("%s/%s: hook too long", tpl.ID, v.Name)
				}
			}
		}
	}
}

func TestMergeBackupRecipe(t *testing.T) {
	rec := catalog.BackupRecipe{Excludes: []catalog.BackupExclude{{Path: "cache"}}, PreHook: "on", PostHook: "off", Pause: true}
	next, kept := mergeBackupRecipe(store.VolumeBackupPolicy{RetainDaily: 3, Excludes: []string{"tmp", "cache"}}, rec)
	if kept || next.RetainDaily != 3 || !slices.Equal(next.Excludes, []string{"tmp", "cache"}) || next.PreHook != "on" || next.PostHook != "off" || next.Quiesce != store.VolumeQuiescePause {
		t.Fatalf("merge = %+v, kept %v", next, kept)
	}
	// One own hook keeps the pair: the recipe's other half must not be mixed in.
	next, kept = mergeBackupRecipe(store.VolumeBackupPolicy{PostHook: "mine"}, rec)
	if !kept || next.PreHook != "" || next.PostHook != "mine" {
		t.Fatalf("own hook = %+v, kept %v", next, kept)
	}
}

func TestVolumeBackupPolicy_OffersRecipe(t *testing.T) {
	rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
	seedRecipeApp(t, db)
	seedServiceWithVolume(t, db)
	get := func() volumeBackupPolicyResource {
		var p volumeBackupPolicyResource
		rec := do(t, rt, cookie, http.MethodGet, recipeTestPolicy, "")
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusOK || p.Recipe == nil {
			t.Fatalf("policy = %d %s", rec.Code, rec.Body)
		}
		return p
	}
	p := get()
	if p.Recipe.State != recipeStateAvailable || p.PreHook != "" || !strings.Contains(p.Recipe.PreHook, "maintenance:mode --on") || p.Recipe.Fingerprint == "" {
		t.Fatalf("recipe = %+v", p.Recipe)
	}
	body, _ := json.Marshal(p.Recipe.Proposed)
	if rec := do(t, rt, cookie, http.MethodPut, recipeTestPolicy, string(body)); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"applied"`) {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body)
	}
	if got := get().Recipe; got.State != recipeStateApplied || got.HooksKept {
		t.Fatalf("after apply = %+v", got)
	}

	// A caller who may not change hooks learns nothing about the saved ones, not even that they match.
	const token = "recipe-readonly"
	seedBoundTestToken(t, db, "tok_recipe_ro", token, AbilityRead)
	rec := bearerGet(rt, recipeTestPolicy, token)
	var ro volumeBackupPolicyResource
	if err := json.Unmarshal(rec.Body.Bytes(), &ro); err != nil || ro.Recipe == nil || ro.Recipe.State != recipeStateNoAccess || ro.Recipe.Proposed != nil || ro.Recipe.Fingerprint != "" || !ro.HooksHidden {
		t.Fatalf("reader = %d %s", rec.Code, rec.Body)
	}

	if rec := do(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/volumes/data/backup-policy", ""); strings.Contains(rec.Body.String(), `"recipe"`) {
		t.Fatalf("app without a template got a recipe: %s", rec.Body)
	}
}

func TestBackupProtect_AppliesOnlyReviewedRecipes(t *testing.T) {
	const path = "/api/v1/backups/protect"
	setup := func(t *testing.T) (*Router, *store.DB, *http.Cookie, string) {
		rt, db, cookie := newCoverageRouter(t, &fakeBackupProtection{}, &fakeOrphanedVolumeManager{})
		seedRecipeApp(t, db)
		saveProtectTarget(t, db, "bt_remote", "https://s3.example.test")
		if err := db.SetVolumeBackupPolicy(context.Background(), store.VolumeBackupPolicy{ServiceName: "cloud", VolumeName: recipeTestVolume, RetainDaily: 5}); err != nil {
			t.Fatal(err)
		}
		var plan backupProtectReport
		_ = json.Unmarshal(do(t, rt, cookie, http.MethodGet, path+"/plan", "").Body.Bytes(), &plan)
		if len(plan.Items) != 1 || plan.Items[0].Recipe == nil || plan.Items[0].Recipe.PreHook == "" {
			t.Fatalf("plan = %+v", plan.Items)
		}
		return rt, db, cookie, plan.Items[0].Recipe.Fingerprint
	}
	recipes := func(fingerprint string) string {
		return `{"recipes":[{"app_name":"cloud","name":"` + recipeTestVolume + `","fingerprint":"` + fingerprint + `"}]}`
	}
	saved := func(t *testing.T, db *store.DB) store.VolumeBackupPolicy {
		p, err := db.GetVolumeBackupPolicy(context.Background(), "cloud", recipeTestVolume)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, tc := range []struct {
		name, body, want string
		reviewed         bool
	}{
		{"not asked", `{}`, "", false},
		{"other commands than shown", recipes("0000000000000000"), protectStatusFailed, false},
		{"reviewed", "", protectStatusCreated, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, cookie, fingerprint := setup(t)
			body := tc.body
			if tc.reviewed {
				body = recipes(fingerprint)
			}
			var rep backupProtectReport
			rec := do(t, rt, cookie, http.MethodPost, path, body)
			if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || len(rep.Items) != 1 {
				t.Fatalf("apply = %d %s", rec.Code, rec.Body)
			}
			if it := rep.Items[0]; it.Status != protectStatusCreated || it.RecipeStatus != tc.want {
				t.Fatalf("item = %+v", it)
			}
			if p := saved(t, db); (p.PreHook != "") != tc.reviewed || (len(p.Excludes) > 0) != tc.reviewed || p.RetainDaily != 5 {
				t.Fatalf("policy = %+v", p)
			}
		})
	}
	t.Run("caller without write:sensitive", func(t *testing.T) {
		rt, db, _, fingerprint := setup(t)
		const token = "recipe-deployer"
		seedBoundTestToken(t, db, "tok_recipe_dep", token, AbilityRead, AbilityDeploy)
		var rep backupProtectReport
		rec := protectDo(t, rt, token, path, recipes(fingerprint))
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || len(rep.Items) != 1 || rep.Items[0].RecipeStatus != protectStatusDenied || rep.Items[0].Recipe != nil {
			t.Fatalf("apply = %d %s", rec.Code, rec.Body)
		}
		if p := saved(t, db); p.PreHook != "" || len(p.Excludes) != 0 {
			t.Fatalf("policy changed: %+v", p)
		}
		// Without a usable target the denied schedule must stay a denial, not a crash.
		rec = protectDo(t, rt, token, path, `{"target_id":"bt_gone"}`)
		if err := json.Unmarshal(rec.Body.Bytes(), &rep); err != nil || rec.Code != http.StatusOK || rep.Items[0].Status != protectStatusDenied {
			t.Fatalf("apply without a target = %d %s", rec.Code, rec.Body)
		}
	})
}
