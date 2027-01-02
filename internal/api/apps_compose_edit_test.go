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
		"bare reference":             composeLoginEnv + "      NOTE: \"$DB_PASSWORD\"\n",
		"command":                    composeLoginEnv + "    command: [\"echo\", \"${DB_PASSWORD}\"]\n",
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
	// A bare name in a shell field stays literal, so nothing moves and nothing is asked for.
	shell := composeLoginEnv + "    command: [\"echo\", \"$DB_PASSWORD\"]\n"
	if code, body := h.post(true, "?base_revision=4", shell, nil); code != http.StatusOK || strings.Contains(body, "stored-") {
		t.Errorf("bare command = %d %s", code, body)
	}
}

// Every place the interpolator fills is judged, and nothing answers with what it filled.
func TestComposeDeployTokenCannotCopyStoredValueByAnyField(t *testing.T) {
	t.Parallel()
	nested := func(depth int) string {
		return strings.Repeat("${NOPE:-", depth) + "${DB_PASSWORD}" + strings.Repeat("}", depth)
	}
	// Sorts after NOTE, so a readable copy is already filled when this one fails to parse.
	const copied = "      NOTE: \"${DB_PASSWORD}\"\n      ZZ: "
	for name, extra := range map[string]string{
		"scale":                   "    scale: \"${DB_PASSWORD}\"\n",
		"scale through a default": "    scale: \"${DB_PASSWORD:-1}\"\n",
		"restart":                 "    restart: \"${DB_PASSWORD}\"\n",
		"label named command":     "    command: [\"echo\", \"${DB_PASSWORD}\"]\n    labels:\n      command: \"$DB_PASSWORD\"\n",
		"env named entrypoint":    "      entrypoint: \"$DB_PASSWORD\"\n    command: [\"echo\", \"${DB_PASSWORD}\"]\n",
		"16 nested":               "      NOTE: \"" + nested(15) + "\"\n",
		"copy beside 17 nested":   copied + "\"" + nested(17) + "\"\n",
		"copy beside NUL in env":  copied + "\"$\\0{DB_PASSWORD}\"\n",
		"copy before NUL in argv": "    command: [\"echo\", \"${DB_PASSWORD}\", \"$\\0{X}\"]\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newComposeEditHarness(t)
			base := composeLoginEnv
			// The command already runs with the value, so only the new entry may be asked for.
			if strings.Contains(extra, `command: ["echo", "${`) {
				base += "    command: [\"echo\", \"${DB_PASSWORD}\"]\n"
			}
			// A number for scale, so only the guard stands between the value and a deploy.
			secret := "stored-pass"
			if strings.HasPrefix(name, "scale") {
				secret = "3"
			}
			h.deploy("", base, map[string]string{"LOGIN": "stored-login", "DB_PASSWORD": secret})
			for _, query := range []string{"", "?base_revision=1"} {
				code, body := h.post(true, query, composeLoginEnv+extra, nil)
				if code != http.StatusBadRequest || !strings.Contains(body, `"missing_variables"`) || strings.Contains(body, "stored-") {
					t.Errorf("%s = %d %s, want refused without the value", query, code, body)
				}
			}
		})
	}
}

// The probe is shown to read-only callers, so healthcheck.test takes no variables, even on a first deploy.
func TestComposeHealthcheckNeverBakesValues(t *testing.T) {
	t.Parallel()
	const check = "    healthcheck:\n      test: [\"CMD-SHELL\", \"ping -p${PW}\"]\n"
	for name, env := range map[string]string{
		"embedded in a url":  "      UPSTREAM: \"https://app:${PW}@db/app\"\n" + check,
		"environment secret": "      MODE: on\n" + check + "    secrets: [token]\nsecrets:\n  token:\n    environment: PW\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newComposeEditHarness(t)
			reader := seedMatrixToken(t, h.db, "read-only", []string{AbilityRead})
			h.deploy("", env, map[string]string{"PW": "stored-pass"})
			req := authedRequest(t, h.cookie, http.MethodGet, "/api/v1/apps/shop-web", "")
			req.Header.Del("Cookie")
			req.Header.Set("Authorization", "Bearer "+reader)
			rec := serve(h.rt, req)
			probe, err := json.Marshal(h.web().Health)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(probe), "ping -p${PW}") || strings.Contains(string(probe), "stored-pass") {
				t.Errorf("probe = %s", probe)
			}
			if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "stored-pass") {
				t.Errorf("read = %d, shows the value: %t", rec.Code, strings.Contains(rec.Body.String(), "stored-pass"))
			}
		})
	}
}

// Stored text that happens to hold the value must not confirm it as a guess.
func TestComposeDeployTokenCannotConfirmGuessedValue(t *testing.T) {
	t.Parallel()
	h := newComposeEditHarness(t)
	const guesses = "      NOTE: \"first stored-pass last\"\n"
	const moved = "      NOTE: \"${DB_PASSWORD}\"\n"
	h.deploy("", composeLoginEnv, map[string]string{"LOGIN": "stored-login", "DB_PASSWORD": "stored-pass"})
	if code, body := h.post(true, "?base_revision=1", composeLoginEnv+guesses, nil); code != http.StatusOK {
		t.Fatalf("guess list = %d %s", code, body)
	}
	if code, body := h.post(true, "?base_revision=2", composeLoginEnv+moved, nil); code != http.StatusBadRequest {
		t.Fatalf("reference over a guess list = %d %s", code, body)
	}
	// Nor does running the field with a made up value first.
	listed := "      DB_PASSWORD: \"x\"\n      NOTE: \"x stored-pass ${DB_PASSWORD}\"\n"
	if code, body := h.post(true, "?base_revision=2", listed, map[string]string{"DB_PASSWORD": "x"}); code != http.StatusOK {
		t.Fatalf("supplied value = %d %s", code, body)
	}
	svc := h.web()
	svc.Env["DB_PASSWORD"] = "stored-pass"
	if err := h.db.SaveDesiredService(t.Context(), *svc); err != nil {
		t.Fatal(err)
	}
	if code, body := h.post(true, "?base_revision=3", listed, nil); code != http.StatusBadRequest {
		t.Fatalf("after a made up value = %d %s", code, body)
	}
}

// Planted text in many fields, or in a field reads hide, must not tell which guess is the value.
func TestComposeDeployTokenCannotTestGuessesInBulk(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		planted []string // field text, by key
		keys    []string
	}{
		"many keys":  {[]string{"wrong${DB_PASSWORD:+}", "stored-pass${DB_PASSWORD:+}"}, []string{"G1", "G2"}},
		"masked key": {[]string{"guess${DB_PASSWORD:+}"}, []string{"API_TOKEN"}},
		"whole line": {[]string{"${DB_PASSWORD}"}, []string{"API_TOKEN"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newComposeEditHarness(t)
			h.deploy("", composeLoginEnv, map[string]string{"LOGIN": "stored-login", "DB_PASSWORD": "stored-pass"})
			planted, moved := composeLoginEnv, composeLoginEnv
			for i, key := range tc.keys {
				planted += "      " + key + ": \"" + tc.planted[i] + "\"\n"
				moved += "      " + key + ": \"${DB_PASSWORD}\"\n"
			}
			if code, body := h.post(true, "?base_revision=1", planted, map[string]string{"DB_PASSWORD": "made-up"}); code != http.StatusOK {
				t.Fatalf("plant = %d %s", code, body)
			}
			svc := h.web()
			svc.Env["DB_PASSWORD"] = "stored-pass"
			if err := h.db.SaveDesiredService(t.Context(), *svc); err != nil {
				t.Fatal(err)
			}
			code, body := h.post(true, "?base_revision=2", moved, nil)
			if code != http.StatusBadRequest || strings.Contains(body, "stored-") {
				t.Fatalf("moved = %d %s, want refused without the value", code, body)
			}
			// Every planted key is asked for, so the answer does not single out a right guess.
			for _, key := range tc.keys {
				if !strings.Contains(body, "web."+key) {
					t.Errorf("%s not named in %s", key, body)
				}
			}
		})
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
