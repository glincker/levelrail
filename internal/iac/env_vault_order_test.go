package iac

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

const vaultOrderHead = "version: 1\nkind: App\nmetadata: {name: web}\nspec:\n  service:\n    build: {type: image, image: \"ghcr.io/acme/web:1\"}\n    port: 3000\n    env:\n"

const vaultOrderRef = "secret://prod/apps/web#key"

func routeFor(method, pattern string, h func(m []string, body map[string]any) (any, error)) fakeRoute {
	return fakeRoute{method: method, re: regexp.MustCompile("^" + pattern + "$"), h: h}
}

// contractFake guards the required key like block mode: DB_HOST may leave env only while a reference holds it.
func contractFake(f *fakeCP, failRef bool) {
	guard := routeFor("PUT", `/api/v1/apps/([^/]+)/env`, func(m []string, b map[string]any) (any, error) {
		a := f.apps[m[1]]
		env, _ := a["env"].(map[string]any)
		next := map[string]any{}
		for k, v := range env {
			next[k] = v
		}
		if set, ok := b["set"].(map[string]any); ok {
			for k, v := range set {
				next[k] = v
			}
		}
		if unset, ok := b["unset"].([]any); ok {
			for _, k := range unset {
				delete(next, k.(string))
			}
		}
		vault, _ := a["vault_env"].(map[string]any)
		if _, plain := next["DB_HOST"]; !plain && vault["DB_HOST"] == nil {
			return nil, &StatusError{Status: http.StatusConflict, Message: "env_contract_blocked"}
		}
		a["env"] = next
		return map[string]any{"env_dirty": true}, nil
	})
	put := routeFor("PUT", `/api/v1/apps/([^/]+)/vault-env/([^/]+)`, func(m []string, _ map[string]any) (any, error) {
		if failRef {
			return nil, &StatusError{Status: http.StatusInternalServerError, Message: "vault down"}
		}
		a := f.apps[m[1]]
		vault, _ := a["vault_env"].(map[string]any)
		if vault == nil {
			vault = map[string]any{}
		}
		vault[m[2]] = map[string]any{"conn": "prod", "path": "apps/web", "key": "key"}
		a["vault_env"] = vault
		return nil, nil
	})
	del := routeFor("DELETE", `/api/v1/apps/([^/]+)/vault-env/([^/]+)`, func(m []string, _ map[string]any) (any, error) {
		vault, _ := f.apps[m[1]]["vault_env"].(map[string]any)
		delete(vault, m[2])
		return nil, nil
	})
	f.routes = append([]fakeRoute{guard, put, del}, f.routes...)
}

func TestApplyMovesRequiredKeyFromEnvToVaultRef(t *testing.T) {
	f := newFake()
	contractFake(f, false)
	opts := Options{Prune: true, Source: "git"}
	applyAll(t, f, vaultOrderHead+"      DB_HOST: plain\n", opts)
	f.writes = nil
	out := applyAll(t, f, vaultOrderHead+"      DB_HOST: "+vaultOrderRef+"\n", opts)
	if !out.OK() {
		t.Fatalf("apply = %+v", out)
	}
	env, _ := f.apps["web"]["env"].(map[string]any)
	vault, _ := f.apps["web"]["vault_env"].(map[string]any)
	if _, plain := env["DB_HOST"]; plain || vault["DB_HOST"] == nil {
		t.Fatalf("env=%v vault=%v", env, vault)
	}
}

func TestApplyMovesRequiredKeyFromVaultRefToEnv(t *testing.T) {
	f := newFake()
	contractFake(f, false)
	opts := Options{Prune: true, Source: "git"}
	applyAll(t, f, vaultOrderHead+"      DB_HOST: "+vaultOrderRef+"\n", opts)
	out := applyAll(t, f, vaultOrderHead+"      DB_HOST: plain\n", opts)
	if !out.OK() {
		t.Fatalf("apply = %+v", out)
	}
	env, _ := f.apps["web"]["env"].(map[string]any)
	vault, _ := f.apps["web"]["vault_env"].(map[string]any)
	if env["DB_HOST"] != "plain" || vault["DB_HOST"] != nil {
		t.Fatalf("env=%v vault=%v", env, vault)
	}
}

func TestApplyFailedRefWriteKeepsPlainKey(t *testing.T) {
	f := newFake()
	opts := Options{Prune: true, Source: "git"}
	applyAll(t, f, vaultOrderHead+"      DB_HOST: plain\n", opts)
	contractFake(f, true)
	f.writes = nil
	res := mustBuild(t, vaultOrderHead+"      DB_HOST: "+vaultOrderRef+"\n", opts)
	if out, err := Apply(t.Context(), f, res, opts, ""); err == nil && out.OK() {
		t.Fatal("expected a failed apply")
	}
	env, _ := f.apps["web"]["env"].(map[string]any)
	if env["DB_HOST"] != "plain" {
		t.Fatalf("plain key lost: %v", env)
	}
	if strings.Contains(strings.Join(f.writes, "\n")+"\n", "/env\n") {
		t.Fatalf("env written after failed ref: %v", f.writes)
	}
}
