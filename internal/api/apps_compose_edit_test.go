package api

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

type composeEditHarness struct {
	t      *testing.T
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
	token  string
}

func newComposeEditHarness(t *testing.T) *composeEditHarness {
	t.Helper()
	rt, db := newTestRouter(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewManager(db, mk)
	rt.secrets, rt.composeSecrets = vault, vault
	return &composeEditHarness{t: t, rt: rt, db: db, cookie: loginTestSession(t, rt, db),
		token: seedMatrixToken(t, db, "deploy-only", []string{AbilityDeploy})}
}

// post deploys env lines for the web service; asToken uses a token that may only deploy.
func (h *composeEditHarness) post(asToken bool, query, env string, variables map[string]string) (int, string) {
	h.t.Helper()
	body, _ := json.Marshal(map[string]any{"compose_yaml": composeWithEnv(env), "variables": variables})
	req := authedRequest(h.t, h.cookie, http.MethodPost, "/api/v1/apps/shop/compose"+query, string(body))
	if asToken {
		req.Header.Del("Cookie")
		req.Header.Set("Authorization", "Bearer "+h.token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := serve(h.rt, req)
	return rec.Code, rec.Body.String()
}

func (h *composeEditHarness) deploy(query, env string, variables map[string]string) {
	h.t.Helper()
	if code, body := h.post(false, query, env, variables); code != http.StatusOK {
		h.t.Fatalf("deploy %s = %d %s", query, code, body)
	}
}

func (h *composeEditHarness) call(method, path, body string) {
	h.t.Helper()
	if rec := serve(h.rt, authedRequest(h.t, h.cookie, method, path, body)); rec.Code >= http.StatusBadRequest {
		h.t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body)
	}
}

func (h *composeEditHarness) web() *store.DesiredService {
	h.t.Helper()
	svc, err := h.db.GetDesiredService(h.t.Context(), "shop-web")
	if err != nil {
		h.t.Fatal(err)
	}
	return svc
}

const composeLoginEnv = "      API_LOGIN: \"${LOGIN:?set it}\"\n      DB_PASSWORD: \"${DB_PASSWORD:?set it}\"\n"

func TestComposeEditKeepsRotatedValues(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	h.deploy("", composeLoginEnv, map[string]string{"LOGIN": "old-login", "DB_PASSWORD": "old-pass"})
	svc := h.web()
	svc.Env["API_LOGIN"], svc.Env["DB_PASSWORD"] = "new$login", "new-pass"
	if err := h.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	h.deploy("?base_revision=1", composeLoginEnv+"      ADDED: \"1\"\n", nil)
	if env := h.web().Env; env["API_LOGIN"] != "new$login" || env["DB_PASSWORD"] != "new-pass" || env["ADDED"] != "1" {
		t.Fatalf("env = %v, want the rotated values", env)
	}
	// A supplied value still wins over both.
	h.deploy("?base_revision=2", composeLoginEnv, map[string]string{"LOGIN": "typed"})
	if env := h.web().Env; env["API_LOGIN"] != "typed" {
		t.Fatalf("env = %v, want the supplied value", env)
	}
	h.call(http.MethodPost, "/api/v1/apps/shop/compose/rollback", `{"revision":2}`)
	if env := h.web().Env; env["API_LOGIN"] != "new$login" || env["DB_PASSWORD"] != "new-pass" {
		t.Fatalf("env = %v, want the values revision 2 ran with", env)
	}
}

func TestComposeKeepsConvertedSecrets(t *testing.T) {
	t.Parallel()
	for name, convert := range map[string]func(*composeEditHarness){
		"convert": func(h *composeEditHarness) {
			for _, k := range []string{"API_LOGIN", "DB_PASSWORD"} {
				h.call(http.MethodPost, "/api/v1/apps/shop-web/env/"+k+"/convert-to-secret", "")
			}
		},
		"set as secret": func(h *composeEditHarness) {
			for _, k := range []string{"API_LOGIN", "DB_PASSWORD"} {
				h.call(http.MethodPut, "/api/v1/apps/shop-web/secrets/"+k, `{"value":"fresh"}`)
			}
		},
		"env apply": func(h *composeEditHarness) {
			h.call(http.MethodPost, "/api/v1/apps/shop-web/env/apply", fmt.Sprintf(
				`{"expected_version":%d,"convert":["API_LOGIN","DB_PASSWORD"]}`, h.rt.envVersionOf(h.t.Context(), "shop-web")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newComposeEditHarness(t)
			h.deploy("", composeLoginEnv, map[string]string{"LOGIN": "plain-login", "DB_PASSWORD": "plain-pass"})
			h.deploy("", composeLoginEnv+"      ADDED: \"1\"\n", map[string]string{"LOGIN": "plain-login"})
			convert(h)
			for rev := 1; rev <= 2; rev++ {
				vars, err := h.rt.loadComposeVariables(t.Context(), "shop", rev)
				if err != nil || vars["LOGIN"] != "" || vars["DB_PASSWORD"] != "" || vars["API_LOGIN"] != "" {
					t.Fatalf("revision %d still holds converted values (%v)", rev, err)
				}
			}
			check := func(step string) {
				t.Helper()
				svc := h.web()
				names := store.SecretEnvNames(svc.SecretEnv)
				for _, k := range []string{"API_LOGIN", "DB_PASSWORD"} {
					if _, plain := svc.Env[k]; plain || !strings.Contains(strings.Join(names, ","), k) {
						t.Fatalf("%s: env = %v secrets = %v, want %s kept as a secret", step, svc.Env, names, k)
					}
				}
			}
			h.deploy("?base_revision=2", composeLoginEnv+"      ADDED: \"2\"\n", nil)
			check("edit")
			h.call(http.MethodPost, "/api/v1/apps/shop/compose/rollback", `{"revision":1}`)
			check("rollback")
		})
	}
}

func TestComposeDeployTokenCannotMoveStoredValues(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	h.deploy("", composeLoginEnv, map[string]string{"LOGIN": "stored-login", "DB_PASSWORD": "stored-pass"})
	for name, env := range map[string]string{
		"new key":                    composeLoginEnv + "      NOTE: \"${DB_PASSWORD}\"\n",
		"nested default":             composeLoginEnv + "      NOTE: \"${NOPE:-x${DB_PASSWORD}}\"\n",
		"saved value in another key": composeLoginEnv + "      NOTE: \"${LOGIN}\"\n",
		"container user":             composeLoginEnv + "    user: \"${DB_PASSWORD}\"\n",
		"scale":                      composeLoginEnv + "    scale: \"${DB_PASSWORD:-1}\"\n",
	} {
		for _, query := range []string{"", "?base_revision=1"} {
			if name == "saved value in another key" && query == "" {
				continue // Without a base the saved value is never loaded.
			}
			code, body := h.post(true, query, env, nil)
			if code != http.StatusBadRequest || !strings.Contains(body, `"missing_variables"`) || strings.Contains(body, "stored-") {
				t.Errorf("%s%s = %d %s, want the value asked for again", name, query, code, body)
			}
		}
	}
	// Planting the reference with a made up value first does not open the field.
	planted := composeLoginEnv + "      NOTE: \"${DB_PASSWORD}\"\n"
	if code, body := h.post(true, "?base_revision=1", planted, map[string]string{"DB_PASSWORD": "guess", "LOGIN": "l"}); code != http.StatusOK {
		t.Fatalf("supplied value = %d %s", code, body)
	}
	svc := h.web()
	svc.Env["DB_PASSWORD"] = "stored-again"
	if err := h.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	if code, body := h.post(true, "?base_revision=2", strings.Replace(planted, "NOTE: \"$", "NOTE: \"x$", 1), nil); code != http.StatusBadRequest {
		t.Fatalf("second step = %d %s", code, body)
	}
	// The same places stay usable, and a caller who may read secrets can move them.
	h.deploy("?base_revision=2", composeLoginEnv+"      NOTE: \"${DB_PASSWORD}\"\n      N: \"1\"\n", nil)
	if code, body := h.post(true, "?base_revision=3", composeLoginEnv+"      N: \"2\"\n", nil); code != http.StatusOK {
		t.Fatalf("unchanged places = %d %s", code, body)
	}
}

// A replayed hold must not turn the base revision's values into supplied ones.
func TestHeldComposeKeepsSavedValuesApart(t *testing.T) {
	t.Parallel()
	opts := composeDeployOpts{variables: map[string]string{"A": "typed"}, saved: map[string]string{"A": "old", "B": "old"}}
	variables, saved := splitHeldComposeVariables(heldComposeVariables(opts))
	if !maps.Equal(variables, opts.variables) || !maps.Equal(saved, opts.saved) {
		t.Fatalf("variables = %v saved = %v", variables, saved)
	}
}

// The check must see the value the deploy ends up using, not the older one saved with the revision.
func TestComposeDeployTokenCannotReadRotatedValue(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	const login = "      API_LOGIN: \"${LOGIN}\"\n"
	h.deploy("", login+"      NOTE: \"was old-login\"\n", map[string]string{"LOGIN": "old-login"})
	svc := h.web()
	svc.Env["API_LOGIN"] = "new-login"
	if err := h.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	if code, body := h.post(true, "?base_revision=1", login+"      NOTE: \"${LOGIN}\"\n", nil); code != http.StatusBadRequest || strings.Contains(body, "new-login") {
		t.Fatalf("moving a rotated value = %d %s, want it asked for again", code, body)
	}
}

// A revision written before a value existed must not pick that value up on a rollback.
func TestComposeRollbackChecksCurrentValues(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	h.deploy("", "      MODE: \"a\"\n", nil)
	if code, body := h.post(true, "", "      NOTE: \"${DB_PASSWORD:-none}\"\n", nil); code != http.StatusOK {
		t.Fatalf("plant = %d %s", code, body)
	}
	h.deploy("", "      DB_PASSWORD: \"${DB_PASSWORD}\"\n", map[string]string{"DB_PASSWORD": "stored-pass"})
	rollback := func(revision string) (int, string) {
		req := authedRequest(t, h.cookie, http.MethodPost, "/api/v1/apps/shop/compose/rollback", `{"revision":`+revision+`}`)
		req.Header.Del("Cookie")
		req.Header.Set("Authorization", "Bearer "+h.token)
		rec := serve(h.rt, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := rollback("2"); code != http.StatusBadRequest || !strings.Contains(body, "DB_PASSWORD") || strings.Contains(body, "stored-pass") {
		t.Fatalf("rollback = %d %s, want the value asked for", code, body)
	}
	if note := h.web().Env["NOTE"]; note != "" {
		t.Fatalf("NOTE = %q after a refused rollback", note)
	}
	// The values a revision ran with come back without the ability.
	h.deploy("", "      DB_PASSWORD: \"other\"\n", nil)
	if code, body := rollback("3"); code != http.StatusOK || h.web().Env["DB_PASSWORD"] != "stored-pass" {
		t.Fatalf("rollback to own values = %d %s", code, body)
	}
}
