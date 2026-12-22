package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const gateRevealPath = "/api/v1/apps/web/preview-policy/reveal-gate-password"
const gateRotatePath = "/api/v1/apps/web/preview-policy/rotate-gate-password"

func gateCall(t *testing.T, f *lifecycleFixture, cookie *http.Cookie, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, path, body))
	return rec
}

func gateStepUp(t *testing.T, f *lifecycleFixture, cookie *http.Cookie, action string) {
	t.Helper()
	rec := gateCall(t, f, cookie, "/api/v1/auth/step-up", stepUpBody(testAdminPassword, action))
	if rec.Code != http.StatusOK {
		t.Fatalf("step up: %d %s", rec.Code, rec.Body.String())
	}
}

func gateAuditRows(t *testing.T, f *lifecycleFixture, action string) []store.AuditEntry {
	t.Helper()
	entries, err := f.db.ListAuditEntries(context.Background(), 500, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []store.AuditEntry
	for _, e := range entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

func TestPreviewGateReveal_NeedsStepUpAndIsAuditedWithoutTheValue(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.send("opened", 9, "sha1")
	pw := generatedGatePassword(t, f)
	cookie := loginTestSession(t, f.rt, f.db)

	if rec := gateCall(t, f, cookie, gateRevealPath, `{}`); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), pw) {
		t.Fatalf("no step up: %d %s", rec.Code, rec.Body.String())
	}
	gateStepUp(t, f, cookie, stepUpActionReveal)
	rec := gateCall(t, f, cookie, gateRevealPath, `{}`)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("reveal: %d no-store %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	var got previewGateRevealResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Password != pw || !got.Generated || got.Username != store.DefaultPreviewGateUsername {
		t.Fatalf("reveal body = %+v err %v", got, err)
	}
	rows := gateAuditRows(t, f, auditActionPreviewGateRevealed)
	if len(rows) != 1 || !strings.Contains(rows[0].Path, "apps/web/preview-policy") {
		t.Fatalf("audit rows = %+v, want one reveal row", rows)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), pw) {
		t.Fatal("audit row holds the password")
	}
}

func TestPreviewGateReveal_ReadOnlyUserIsRefused(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.send("opened", 9, "sha1")
	viewer := store.User{ID: "user_viewer", Email: "viewer@example.com", DisplayName: "V", Abilities: []string{AbilityRead}, CreatedAt: time.Now()}
	if err := f.db.CreateUser(context.Background(), viewer); err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, f.rt, viewer.ID)
	for _, path := range []string{gateRevealPath, gateRotatePath} {
		if rec := gateCall(t, f, cookie, path, `{}`); rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), generatedGatePassword(t, f)) {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestPreviewGateReveal_OperatorPasswordIsNeverReadable(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.send("opened", 9, "sha1")
	cookie := loginTestSession(t, f.rt, f.db)
	put := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(put, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", `{"gate_password":"operator-chosen-pw"}`))
	if put.Code != http.StatusOK {
		t.Fatalf("set own password: %d %s", put.Code, put.Body.String())
	}
	gateStepUp(t, f, cookie, stepUpActionReveal)
	rec := gateCall(t, f, cookie, gateRevealPath, `{}`)
	if rec.Code != http.StatusConflict || errorCode(t, rec) != errCodeGatePasswordNotGen || strings.Contains(rec.Body.String(), "operator-chosen-pw") {
		t.Fatalf("operator password reveal: %d %s", rec.Code, rec.Body.String())
	}
	if len(gateAuditRows(t, f, auditActionPreviewGateRevealed)) != 0 {
		t.Fatal("a refused reveal wrote a reveal audit row")
	}
}

func TestPreviewGateRotate_ChangesPasswordAndUpdatesGatedPreviews(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	// The fixture swaps the master key after wiring the domain secrets, so point both at one manager.
	f.rt.domainBasicAuthSecrets = f.rt.secrets.(*secrets.Manager)
	f.send("opened", 9, "sha1")
	ctx := context.Background()
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil || p.Domain == "" {
		t.Fatalf("preview = %+v err %v", p, err)
	}
	old := generatedGatePassword(t, f)
	cookie := loginTestSession(t, f.rt, f.db)

	if rec := gateCall(t, f, cookie, gateRotatePath, `{}`); rec.Code != http.StatusForbidden {
		t.Fatalf("rotate without step up: %d", rec.Code)
	}
	gateStepUp(t, f, cookie, stepUpActionManage)
	rec := gateCall(t, f, cookie, gateRotatePath, `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body.String())
	}
	fresh := generatedGatePassword(t, f)
	if fresh == old || strings.Contains(rec.Body.String(), fresh) || strings.Contains(rec.Body.String(), old) {
		t.Fatalf("rotated = %v, body leaks = %s", fresh != old, rec.Body.String())
	}
	var res previewGateRotateResource
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || !res.Rotated || res.PreviewsUpdated != 1 {
		t.Fatalf("rotate body = %+v err %v", res, err)
	}
	domainPw, err := f.rt.secrets.Resolve(ctx, store.DomainBasicAuthSecretsKey(p.Domain), store.DomainBasicAuthPasswordEnvKey)
	if err != nil || domainPw != fresh {
		t.Fatalf("gated domain still holds the old password (err %v)", err)
	}
	rows := gateAuditRows(t, f, auditActionPreviewGateRotated)
	raw, _ := json.Marshal(rows)
	if len(rows) != 1 || strings.Contains(string(raw), fresh) {
		t.Fatalf("rotate audit = %s", raw)
	}
}

func TestPreviewGate_EnsureWritesMarkerFirstAndRepairsMissingMarker(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	ctx := context.Background()
	service := previewGateSecretPrefix + "web"

	// A crash after the marker leaves no password; the next call regenerates it.
	if err := f.rt.secrets.SetValueGuarded(ctx, service, previewGateGeneratedKey, "1", true); err != nil {
		t.Fatal(err)
	}
	pw, err := f.rt.ensurePreviewGatePassword(ctx, "web")
	if err != nil || pw == "" || !f.rt.previewGatePasswordIsGenerated(ctx, "web") {
		t.Fatalf("regenerate after marker only: %q %v", pw, err)
	}

	// A password with no marker is repaired to not generated, never revealed.
	if err := f.rt.secrets.DeleteAll(ctx, service); err != nil {
		t.Fatal(err)
	}
	if err := f.rt.secrets.SetValueGuarded(ctx, service, previewGateSecretKey, "legacy-pw", true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.rt.ensurePreviewGatePassword(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.rt.secrets.Exists(ctx, service, previewGateGeneratedKey); !ok || f.rt.previewGatePasswordIsGenerated(ctx, "web") {
		t.Fatal("a missing marker was not repaired to not generated")
	}
}

func TestPreviewGate_PutOnFreshAppEnablesGateWithoutAPassword(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	cookie := loginTestSession(t, f.rt, f.db)
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-policy", `{"gate_basic_auth":true}`))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "gate_password is required") {
		t.Fatalf("PUT: %d %s", rec.Code, rec.Body.String())
	}
	if !f.rt.previewGatePasswordIsGenerated(context.Background(), "web") {
		t.Fatal("no generated password was prepared")
	}
}

type failGatePasswordWrite struct{ SecretSetter }

func (s failGatePasswordWrite) SetValueGuarded(ctx context.Context, service, key, value string, overwrite bool) error {
	if key == previewGateSecretKey {
		return errors.New("write failed")
	}
	return s.SecretSetter.SetValueGuarded(ctx, service, key, value, overwrite)
}

func TestPreviewGateRotate_FailedWriteKeepsTheOldPassword(t *testing.T) {
	f, _ := unconfiguredGateFixture(t)
	f.send("opened", 9, "sha1")
	old := generatedGatePassword(t, f)
	cookie := loginTestSession(t, f.rt, f.db)
	gateStepUp(t, f, cookie, stepUpActionManage)

	orig := f.rt.secrets
	f.rt.secrets = failGatePasswordWrite{orig}
	rec := gateCall(t, f, cookie, gateRotatePath, `{}`)
	f.rt.secrets = orig
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body.String())
	}
	if generatedGatePassword(t, f) != old || !f.rt.previewGatePasswordIsGenerated(context.Background(), "web") {
		t.Fatal("a failed rotate lost the old password")
	}
}
