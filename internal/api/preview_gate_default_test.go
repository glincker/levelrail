package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// unconfiguredGateFixture is an install that never touched the preview gate:
// no saved settings, a master key, a preview domain, and a captured log.
func unconfiguredGateFixture(t *testing.T) (*lifecycleFixture, *bytes.Buffer) {
	t.Helper()
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
	withPreviewSecrets(t, f.rt)
	logs := &bytes.Buffer{}
	f.rt.logger = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	return f, logs
}

func generatedGatePassword(t *testing.T, f *lifecycleFixture) string {
	t.Helper()
	pw, err := f.rt.secrets.Resolve(context.Background(), previewGateSecretPrefix+"web", previewGateSecretKey)
	if err != nil || pw == "" {
		t.Fatalf("no generated gate password stored: %q %v", pw, err)
	}
	return pw
}

func TestPreviewGate_DefaultsOnAndGeneratesCredentials(t *testing.T) {
	f, logs := unconfiguredGateFixture(t)
	ctx := context.Background()
	if s := f.rt.previewSettings(ctx, "web"); !s.GateBasicAuth || s.GateUsername != store.DefaultPreviewGateUsername {
		t.Fatalf("default settings = %+v, want the gate on with the default user", s)
	}

	if rec := f.send("opened", 9, "sha1"); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body.String())
	}
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil || p.Status != store.PreviewStatusActive || p.Domain == "" {
		t.Fatalf("preview = %+v err %v, want active with a domain", p, err)
	}
	auth, found, err := f.db.GetDomainBasicAuth(ctx, p.Domain)
	if err != nil || !found || auth.Username != store.DefaultPreviewGateUsername {
		t.Fatalf("gate row = %+v found %v err %v, want the default user", auth, found, err)
	}
	pw := generatedGatePassword(t, f)
	if len(pw) < 24 {
		t.Fatalf("generated password has %d chars, want at least 24", len(pw))
	}

	// A second deploy on the same install keeps the credential.
	f.send("synchronize", 9, "sha2")
	if again := generatedGatePassword(t, f); again != pw {
		t.Fatal("the generated password changed on the next deploy")
	}

	// The value must not leak into logs, the PR comment, audit rows or the stored status.
	leaks := map[string]string{"logs": logs.String(), "comment": strings.Join(commentBodies(&f.fake.prComments), "\n"), "status reason": p.StatusReason}
	entries, err := f.db.ListAuditEntries(ctx, 200, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(entries)
	leaks["audit"] = string(raw)
	for where, text := range leaks {
		if strings.Contains(text, pw) {
			t.Errorf("generated gate password leaked into %s", where)
		}
	}
	if body := strings.Join(commentBodies(&f.fake.prComments), "\n"); !strings.Contains(body, "protected by a username and password") {
		t.Errorf("comment does not say the preview is protected: %q", body)
	}
}

func TestPreviewGate_GetNeverCarriesThePassword(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.send("opened", 9, "sha1")
	pw := generatedGatePassword(t, f)
	cookie := loginTestSession(t, f.rt, f.db)

	get := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(get, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/preview-policy", ""))
	if get.Code != http.StatusOK || strings.Contains(get.Body.String(), pw) || strings.Contains(get.Body.String(), "generated_gate_password") {
		t.Fatalf("GET: %d, the response must not carry the password: %s", get.Code, get.Body.String())
	}
	if !strings.Contains(get.Body.String(), `"gate_generated":true`) {
		t.Fatalf("GET does not flag a generated password: %s", get.Body.String())
	}
	put := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(put, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", `{"ttl_hours":12}`))
	if put.Code != http.StatusOK || strings.Contains(put.Body.String(), pw) {
		t.Fatalf("PUT: %d, the response must not carry the password", put.Code)
	}
}

func TestPreviewGate_NoMasterKeyStillFailsClosedByDefault(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.rt.secrets = nil
	f.send("opened", 9, "sha1")
	assertGateFailedClosed(t, f)
}

func TestPreviewGate_GateFailureOnImageAndBranchPathsLeavesNoDomain(t *testing.T) {
	t.Run("image preview", func(t *testing.T) {
		f, _ := unconfiguredGateFixture(t)
		f.rt.secrets = nil
		cookie := loginTestSession(t, f.rt, f.db)
		rec := postImagePreview(t, f.rt, cookie, "7")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d body %s, want 500", rec.Code, rec.Body.String())
		}
		p, err := f.db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 7)
		if err != nil || p.Status != store.PreviewStatusFailed || p.Domain != "" {
			t.Fatalf("preview = %+v err %v, want failed with no domain", p, err)
		}
		if _, err := f.db.GetDesiredService(context.Background(), p.PreviewAppID); err == nil {
			t.Error("the image preview service is still desired")
		}
	})
	t.Run("branch deploy", func(t *testing.T) {
		f, _ := unconfiguredGateFixture(t)
		f.rt.secrets = nil
		setBranchDeployPolicy(t, f.rt, f.db, `{"mode":"patterns","patterns":["dev"]}`)
		rec := sendBranchPush(f.rt, f.secret, "refs/heads/dev", "sha-a")
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d body %s, want 500", rec.Code, rec.Body.String())
		}
		rows, err := f.db.ListBranchDeploysByApp(context.Background(), "web")
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows = %+v err %v", rows, err)
		}
		if rows[0].Domain != "" || rows[0].Status == store.PreviewStatusActive {
			t.Fatalf("branch deploy = %+v, want failed with no domain", rows[0])
		}
	})
}

func TestPreviewMulti_NeverInheritsRuntimePrivileges(t *testing.T) {
	rt, _, _, seq := setUpPreviewApp(t)
	rec := &recordingMultiBuilder{sequencedBuilder: seq}
	rt.builder = rec
	runtime := &spec.RuntimeOptions{
		CapAdd:     []string{"NET_ADMIN"},
		ExtraHosts: []string{"db.internal:10.0.0.9"},
		Sysctls:    map[string]string{"net.core.somaxconn": "1024"},
		Ulimits:    map[string]spec.Ulimit{"nofile": {Soft: 1 << 20, Hard: 1 << 20}},
	}
	gs := store.GitSource{Services: map[string]spec.Service{"api": {Port: 8080, Runtime: runtime}}}

	if _, _, err := rt.deployPreviewMulti(context.Background(), "web", "web-pr-3", gs, "/tmp/src", "abc123", "", previewEnvVars{PRNumber: 3, Branch: "feat"}); err != nil {
		t.Logf("deployPreviewMulti: %v", err)
	}
	if len(rec.multi) != 1 {
		t.Fatalf("DeploySpec calls = %d, want 1", len(rec.multi))
	}
	if got := rec.multi[0].Services["api"].Runtime; got != nil {
		t.Fatalf("preview service kept runtime options: %+v", got)
	}
}
