package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/secrets"
)

const promptedYAML = "services:\n  web:\n    image: nginx:1.27\n    environment:\n      LEAK: \"${WEB_COMMAND_SECRET_1:-}\"\n    command: [\"serve\", \"--token\", \"${SERVICE_SECRET_WEB_COMMAND_SECRET_1}\"]\n"

func promptedRouter(t *testing.T, logs *bytes.Buffer) (*Router, *http.Cookie, *secrets.Manager) {
	t.Helper()
	db := openTestDB(t)
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sm := secrets.NewManager(db, mk)
	rt := NewRouter(slog.New(slog.NewTextHandler(logs, nil)), testBrand(), db, WithComposeSecrets(sm))
	return rt, loginTestSession(t, rt, db), sm
}

func sendPrompted(t *testing.T, rt *Router, cookie *http.Cookie, payload any) (int, string) {
	t.Helper()
	var raw string
	switch p := payload.(type) {
	case string:
		raw = p
	default:
		b, _ := json.Marshal(p)
		raw = string(b)
	}
	req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/tpl/compose", raw)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestComposeEnvelope_PromptedSecretSealedNotInDesiredState(t *testing.T) {
	var logs bytes.Buffer
	rt, cookie, sm := promptedRouter(t, &logs)
	send := func(env map[string]string) (int, string) {
		return sendPrompted(t, rt, cookie, map[string]any{"compose_yaml": promptedYAML, "env": env})
	}

	if code, body := send(nil); code != http.StatusBadRequest || !strings.Contains(body, "WEB_COMMAND_SECRET_1") {
		t.Fatalf("missing value: %d %s", code, body)
	}
	if code, _ := send(map[string]string{"OTHER": "x"}); code != http.StatusBadRequest {
		t.Fatalf("non prompt key accepted: %d", code)
	}
	const secret = "s3cr3t-value-xyz"
	code, body := send(map[string]string{"WEB_COMMAND_SECRET_1": secret})
	if code != http.StatusOK {
		t.Fatalf("deploy: %d %s", code, body)
	}
	if strings.Contains(body, secret) || !strings.Contains(body, "SERVICE_SECRET_WEB_COMMAND_SECRET_1") {
		t.Errorf("deploy response must carry the placeholder only: %s", body)
	}
	stored, err := sm.Resolve(context.Background(), "tpl-web", compose.PromptedArgSecretKey("WEB_COMMAND_SECRET_1"))
	if err != nil || stored != secret {
		t.Fatalf("sealed value = %q, %v", stored, err)
	}

	for _, path := range []string{"/api/v1/apps/tpl", "/api/v1/apps"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, path, ""))
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("GET %s returned the prompted value", path)
		}
	}
	if strings.Contains(logs.String(), secret) {
		t.Error("prompted value leaked into logs")
	}

	// Redeploy without env keeps working from the sealed value.
	if code, body := send(nil); code != http.StatusOK {
		t.Fatalf("redeploy without env: %d %s", code, body)
	}
}

func TestComposeEnvelope_PromptedValueNotInterpolatedElsewhere(t *testing.T) {
	var logs bytes.Buffer
	rt, cookie, _ := promptedRouter(t, &logs)
	const secret = "s3cr3t-value-xyz"
	code, body := sendPrompted(t, rt, cookie, map[string]any{"compose_yaml": promptedYAML, "env": map[string]string{"WEB_COMMAND_SECRET_1": secret}})
	if code != http.StatusOK || strings.Contains(body, secret) {
		t.Fatalf("deploy: %d %s", code, body)
	}
}

func TestComposeEnvelope_EmptyYAMLFallsBackToRawBody(t *testing.T) {
	var logs bytes.Buffer
	rt, cookie, _ := promptedRouter(t, &logs)
	raw := `{"services":{"web":{"image":"nginx:1.27"}}}`
	if code, body := sendPrompted(t, rt, cookie, raw); code != http.StatusOK {
		t.Fatalf("raw JSON compose: %d %s", code, body)
	}
	yaml := "services:\n  web:\n    image: nginx:1.27\n"
	if code, body := sendPrompted(t, rt, cookie, yaml); code != http.StatusOK {
		t.Fatalf("raw YAML labeled as JSON: %d %s", code, body)
	}
}

func TestPendingComposeSecrets_ChangedPromptedValueMarksNamespace(t *testing.T) {
	mem := memComposeSecrets{}
	rt := &Router{composeSecrets: mem}
	key := compose.PromptedArgSecretKey("WEB_COMMAND_SECRET_1")
	flush := func(v string) *pendingComposeSecrets {
		p := &pendingComposeSecrets{rt: rt}
		p.add("tpl-web", key, v)
		if err := p.flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		return p
	}
	flush("one")
	if p := flush("one"); p.changed["tpl-web"] {
		t.Error("an unchanged value must not force a recreate")
	}
	if p := flush("two"); !p.changed["tpl-web"] {
		t.Error("a new value must force a recreate")
	}
}

// A service key that spells another app's service namespace must be refused the
// same way whether or not that namespace holds a sealed value.
func TestComposeEnvelope_ForeignNamespaceRefusalIgnoresSealedState(t *testing.T) {
	var logs bytes.Buffer
	rt, cookie, sm := promptedRouter(t, &logs)
	deploy := func(app, yaml string) (int, string) {
		raw, _ := json.Marshal(map[string]any{"compose_yaml": yaml, "env": map[string]string{}})
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/compose", string(raw))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := deploy("a-b", "services:\n  web:\n    image: nginx:1.27\n"); code != http.StatusOK {
		t.Fatalf("seed deploy: %d %s", code, body)
	}
	probe := strings.Replace(promptedYAML, "  web:", "  b-web:", 1)
	codeUnsealed, bodyUnsealed := deploy("a", probe)
	if err := sm.SetValue(context.Background(), "a-b-web", compose.PromptedArgSecretKey("WEB_COMMAND_SECRET_1"), "x"); err != nil {
		t.Fatal(err)
	}
	codeSealed, bodySealed := deploy("a", probe)
	strip := regexp.MustCompile(`"request_id":"[^"]*"`)
	bodyUnsealed, bodySealed = strip.ReplaceAllString(bodyUnsealed, ""), strip.ReplaceAllString(bodySealed, "")
	if codeUnsealed != codeSealed || bodyUnsealed != bodySealed {
		t.Fatalf("response depends on foreign sealed state: %d %s vs %d %s", codeUnsealed, bodyUnsealed, codeSealed, bodySealed)
	}
}

func TestComposeEnvelope_VariablesFillRequiredOnFirstDeploy(t *testing.T) {
	var logs bytes.Buffer
	rt, cookie, _ := promptedRouter(t, &logs)
	const value = "first-deploy-value"
	yaml := "services:\n  db:\n    image: postgres:17\n    environment:\n      POSTGRES_PASSWORD: \"${DB_PASSWORD:?set it}\"\n"
	send := func(vars map[string]string) (int, string) {
		return sendPrompted(t, rt, cookie, map[string]any{"compose_yaml": yaml, "variables": vars})
	}
	if code, body := send(nil); code != http.StatusBadRequest || !strings.Contains(body, "DB_PASSWORD") {
		t.Fatalf("missing variable: %d %s", code, body)
	}
	if code, _ := send(map[string]string{"BAD-NAME": value}); code != http.StatusBadRequest {
		t.Fatalf("bad name accepted: %d", code)
	}
	if code, body := send(map[string]string{"DB_PASSWORD": value}); code != http.StatusOK {
		t.Fatalf("deploy: %d %s", code, body)
	}
	svc, err := rt.apps.GetDesiredService(context.Background(), "tpl-db")
	if err != nil || svc.Env["POSTGRES_PASSWORD"] != value {
		t.Fatalf("service = %+v, %v", svc, err)
	}
	if strings.Contains(logs.String(), value) {
		t.Error("variable value leaked into logs")
	}
}
