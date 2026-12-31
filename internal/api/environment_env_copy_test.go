package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func copyEnvFixture(t *testing.T) (*Router, *store.DB, *secrets.Manager, *http.Cookie) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey: %v", err)
	}
	manager := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSecretSetter(manager))
	cookie := loginTestSession(t, rt, db)
	envCompareFixture(t, db, manager)
	return rt, db, manager, cookie
}

func postEnvCopy(t *testing.T, rt *Router, cookie *http.Cookie, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/environments/env_b/env/copy", body))
	return rec
}

func TestEnvironmentEnvCopy_DryRunChangesNothingAndSkipsExisting(t *testing.T) {
	rt, db, _, cookie := copyEnvFixture(t)
	rec := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_a","keys":["ENV_PLAIN_A","ENV_ONLY_SECRET","MIXED"],"dry_run":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got environmentEnvCopyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]environmentEnvCopyResult{
		"ENV_PLAIN_A":     {Key: "ENV_PLAIN_A", Action: envCopyAdd},
		"ENV_ONLY_SECRET": {Key: "ENV_ONLY_SECRET", Action: envCopyAdd, Secret: true},
		"MIXED":           {Key: "MIXED", Action: envCopySkip, Secret: true},
	}
	if len(got.Results) != len(want) {
		t.Fatalf("results = %+v", got.Results)
	}
	for _, r := range got.Results {
		if want[r.Key] != r {
			t.Errorf("result %+v, want %+v", r, want[r.Key])
		}
	}
	vars, err := db.ListEnvironmentEnvVars(context.Background(), "env_b")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := vars["ENV_PLAIN_A"]; ok {
		t.Fatal("dry run wrote a key")
	}
}

// The copy rewrites the whole target, so it must read it after a write in progress, not before.
func TestEnvironmentEnvCopy_KeepsAVarWrittenMeanwhile(t *testing.T) {
	rt, db, _, cookie := copyEnvFixture(t)
	ctx := context.Background()
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/environments/env_b/env/copy", `{"from_environment_id":"env_a","keys":["ENV_PLAIN_A"]}`)
	var rec *httptest.ResponseRecorder
	holdSharedEnvWrites(t, func() { rec = serve(rt, req) }, func() {
		// A preview writes nothing, so it does not wait.
		if dry := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_a","keys":["ENV_PLAIN_A"],"dry_run":true}`); dry.Code != http.StatusOK {
			t.Fatalf("dry run = %d: %s", dry.Code, dry.Body.String())
		}
		vars, err := db.ListEnvironmentEnvVars(ctx, "env_b")
		if err != nil {
			t.Fatal(err)
		}
		vars["WRITTEN_MEANWHILE"] = "keep"
		if err := db.SetEnvironmentEnvVars(ctx, "env_b", vars); err != nil {
			t.Fatal(err)
		}
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("copy = %d: %s", rec.Code, rec.Body.String())
	}
	vars, err := db.ListEnvironmentEnvVars(ctx, "env_b")
	if err != nil {
		t.Fatal(err)
	}
	if vars["WRITTEN_MEANWHILE"] != "keep" || vars["ENV_PLAIN_A"] != "a-value" {
		t.Fatalf("target vars = %+v, want the copied key and the one written meanwhile", vars)
	}
}

func TestEnvironmentEnvCopy_SecretStaysSecretAndNeverReturned(t *testing.T) {
	rt, db, manager, cookie := copyEnvFixture(t)
	rec := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_a","keys":["ENV_PLAIN_A","ENV_ONLY_SECRET","MIXED"],"overwrite":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, plain := range append(secretPlaintexts, "a-value") {
		if strings.Contains(rec.Body.String(), plain) {
			t.Errorf("response leaks %q", plain)
		}
	}
	ctx := context.Background()
	keys, err := db.ListEnvironmentSecretEnvKeys(ctx, "env_b")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(keys, "ENV_ONLY_SECRET") || !slices.Contains(keys, "MIXED") {
		t.Fatalf("secret keys on target = %v", keys)
	}
	vars, _ := db.ListEnvironmentEnvVars(ctx, "env_b")
	if vars["ENV_PLAIN_A"] != "a-value" || vars["ENV_PLAIN_B"] != "b-value" {
		t.Fatalf("plain vars on target = %v", vars)
	}
	if _, ok := vars["ENV_ONLY_SECRET"]; ok {
		t.Fatal("secret key leaked into plain vars")
	}
	got, err := manager.Resolve(ctx, store.EnvironmentEnvSecretsKey("env_b"), "ENV_ONLY_SECRET")
	if err != nil || got != "env-a-secret-plaintext" {
		t.Fatalf("target secret = %q, %v", got, err)
	}
}

func TestEnvironmentEnvCopy_NoOverwriteKeepsExistingValue(t *testing.T) {
	rt, db, _, cookie := copyEnvFixture(t)
	rec := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_a","keys":["MIXED"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	vars, _ := db.ListEnvironmentEnvVars(context.Background(), "env_b")
	if vars["MIXED"] != "mixed-b-plain-value" {
		t.Fatalf("MIXED = %q, want it kept", vars["MIXED"])
	}
}

func TestEnvironmentEnvCopy_RejectsUnknownKeyAndSameEnvironment(t *testing.T) {
	rt, _, _, cookie := copyEnvFixture(t)
	if rec := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_a","keys":["NOPE_KEY"]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown key status = %d", rec.Code)
	}
	if rec := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_b","keys":["MIXED"]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("same env status = %d", rec.Code)
	}
}

func TestEnvironmentEnvCopy_SourceReadRefused(t *testing.T) {
	f := newVisibilityFixture(t)
	rec := f.do(t, asGuestSession, http.MethodPost, "/api/v1/environments/env_dev/env/copy", `{"from_environment_id":"env_production","keys":["SOME_KEY"],"dry_run":true}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body.String())
	}
}

func TestEnvironmentEnvCopy_MarksAppsOnlyOnChange(t *testing.T) {
	rt, db, _, cookie := copyEnvFixture(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "envapp", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "envapp", "env_b"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"ENV_PLAIN_A", "ENV_ONLY_SECRET", "MIXED"} {
		for _, want := range []bool{true, false} {
			if err := db.RestartService(ctx, "envapp"); err != nil {
				t.Fatal(err)
			}
			rec := postEnvCopy(t, rt, cookie, `{"from_environment_id":"env_a","keys":["`+key+`"],"overwrite":true}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("copy %s = %d", key, rec.Code)
			}
			if got, _ := db.GetDesiredService(ctx, "envapp"); got.EnvDirty != want {
				t.Errorf("copy %s: env_dirty = %v, want %v", key, got.EnvDirty, want)
			}
		}
	}
}

func TestEnvironmentEnvCopy_UnreadableSecretKeepsTargetPlainValue(t *testing.T) {
	rt, db, _, _ := copyEnvFixture(t)
	ctx := context.Background()
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_cp", Name: "tok_cp", TokenHash: hashToken("copy-plain"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		`{"from_environment_id":"env_a","keys":["MIXED"],"overwrite":true,"dry_run":true}`,
		`{"from_environment_id":"env_a","keys":["MIXED"],"overwrite":true}`,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/environments/env_b/env/copy", body, "copy-plain"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out environmentEnvCopyResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Results) != 1 || out.Results[0].Action != envCopySkip {
			t.Fatalf("results = %+v, want one skip", out.Results)
		}
	}
	vars, err := db.ListEnvironmentEnvVars(ctx, "env_b")
	if err != nil {
		t.Fatal(err)
	}
	if vars["MIXED"] != "mixed-b-plain-value" {
		t.Fatalf("MIXED = %q, want it kept", vars["MIXED"])
	}
}

func TestEnvironmentEnvCopy_PreviewMatchesDeclared(t *testing.T) {
	rt, db, _, _ := copyEnvFixture(t)
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_cp", Name: "tok_cp", TokenHash: hashToken("copy-plain"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	for _, dryRun := range []string{"true", "false"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/environments/env_b/env/copy", `{"from_environment_id":"env_a","keys":["ENV_ONLY_SECRET"],"dry_run":`+dryRun+`}`, "copy-plain"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var out environmentEnvCopyResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Results) != 1 || out.Results[0].Action != envCopyDeclared {
			t.Fatalf("dry_run=%s results = %+v, want one declared", dryRun, out.Results)
		}
	}
}
