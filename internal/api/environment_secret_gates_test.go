package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestEnvironmentClone_VaultRefsAndRegistryCredentialNeedConsent(t *testing.T) {
	rt, _, _, _ := cloneConsentRouter(t)
	db := rt.environments.(*store.DB)
	ctx := context.Background()
	web, err := db.GetDesiredService(ctx, "web")
	if err != nil || web == nil {
		t.Fatalf("load web: %v", err)
	}
	web.VaultEnv = map[string]store.VaultEnvRef{"DB_PASS": {Path: "kv/app", Key: "pass"}}
	web.RegistryCredentialID = "cred_1"
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatalf("save web: %v", err)
	}
	rec := postCloneBearer(rt, "clone-consent-plain", `{"new_environment_name":"preview-vault"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredService(ctx, "web-preview-vault")
	if err != nil || got == nil {
		t.Fatalf("load clone: %v", err)
	}
	if len(got.VaultEnv) != 0 || got.RegistryCredentialID != "" {
		t.Fatalf("clone kept vault refs or registry credential: %+v", got.VaultEnv)
	}
	declared := false
	for _, s := range got.SecretEnv {
		if s.Name == "DB_PASS" {
			declared = true
		}
	}
	if !declared {
		t.Fatal("vault key was not declared as a needs-value secret")
	}
}

func TestEnvironmentEnvCopy_SecretValuesNeedReadSensitive(t *testing.T) {
	rt, db, manager, _ := copyEnvFixture(t)
	ctx := context.Background()
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_cp", Name: "tok_cp", TokenHash: hashToken("copy-plain"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/environments/env_b/env/copy", `{"from_environment_id":"env_a","keys":["ENV_ONLY_SECRET"],"overwrite":true}`, "copy-plain"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if v, err := manager.Resolve(ctx, store.EnvironmentEnvSecretsKey("env_b"), "ENV_ONLY_SECRET"); err == nil && v != "" {
		t.Fatal("secret value copied without read:sensitive")
	}
	var out environmentEnvCopyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 1 || out.Results[0].Action != envCopyDeclared {
		t.Fatalf("results = %+v, want one declared", out.Results)
	}
	keys, err := db.ListEnvironmentSecretEnvKeys(ctx, "env_b")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, k := range keys {
		if k == "ENV_ONLY_SECRET" {
			found = true
		}
	}
	if !found {
		t.Fatal("key was not declared on the target")
	}
}

func TestAppClone_WriteOnlyCallerDoesNotCarrySecretRefs(t *testing.T) {
	rt, _, _, _ := cloneConsentRouter(t)
	db := rt.apps.(*store.DB)
	ctx := context.Background()
	web, err := db.GetDesiredService(ctx, "web")
	if err != nil || web == nil {
		t.Fatalf("load web: %v", err)
	}
	web.VaultEnv = map[string]store.VaultEnvRef{"DB_PASS": {Path: "kv/app", Key: "pass"}}
	web.RegistryCredentialID = "cred_1"
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatalf("save web: %v", err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "tok_w", Name: "tok_w", TokenHash: hashToken("app-clone-write"), Abilities: []string{AbilityRead, AbilityWrite}}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/apps/web/clone", `{"new_name":"web-dup"}`, "app-clone-write"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetDesiredService(ctx, "web-dup")
	if err != nil || got == nil {
		t.Fatalf("load clone: %v", err)
	}
	if len(got.VaultEnv) != 0 || got.RegistryCredentialID != "" {
		t.Fatalf("clone kept secret refs for a caller without read:sensitive")
	}
}
