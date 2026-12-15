package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/buildrecord"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagelife"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/store"
)

func TestServiceImageSignatureGate(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.imageVerifyMode = ImageVerifyEnforce
	rt.imageSigGate = &imagesig.Gate{Registry: downRegistry}
	ctx := context.Background()
	digest := "registry.example.com/team/app@sha256:" + strings.Repeat("a", 64)

	if st, msg := rt.enforceServiceImageSignature(ctx, store.DesiredService{Image: "app:1.0"}); st != http.StatusConflict || !strings.Contains(msg, "not pinned") {
		t.Fatalf("tag = %d %q, want refusal as not pinned", st, msg)
	}
	if st, msg := rt.enforceServiceImageSignature(ctx, store.DesiredService{Image: digest}); st != http.StatusConflict || !strings.Contains(msg, "failed verification") {
		t.Fatalf("unsigned digest = %d %q, want refusal with reason", st, msg)
	}
	rows, err := rt.auditLog.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	refused := 0
	for _, e := range rows {
		if e.Action == auditActionImageSignatureChecked && strings.Contains(e.Detail, `"outcome":"blocked"`) {
			refused++
		}
	}
	if refused != 2 {
		t.Fatalf("refusal audit rows = %d, want 2", refused)
	}
	spoofed := store.DesiredService{Name: "web", Image: "app:abc", ImageID: "sha256:" + strings.Repeat("b", 64), ImageIDRef: "app:abc"}
	if st, msg := rt.enforceServiceImageSignature(ctx, spoofed); st != http.StatusConflict || !strings.Contains(msg, "built by Levelrail") {
		t.Fatalf("spoofed local tag = %d %q, want refusal", st, msg)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := buildrecord.NewSigner(priv).Sign(buildrecord.Claims{App: "web", Digest: spoofed.ImageID, BuilderTrust: buildrecord.TierServer})
	if err != nil {
		t.Fatal(err)
	}
	rt.imageSigGate = &imagesig.Gate{
		Registry:     downRegistry,
		BuildRecords: func(context.Context, string, string) (buildrecord.Signed, bool, error) { return rec, true, nil },
		BuildKey:     func() ed25519.PublicKey { return pub },
	}
	if st, _ := rt.enforceServiceImageSignature(ctx, spoofed); st != 0 {
		t.Fatalf("recorded local build = %d, want skipped", st)
	}
	other := spoofed
	other.Name = "other"
	if st, _ := rt.enforceServiceImageSignature(ctx, other); st != http.StatusConflict {
		t.Fatalf("build record of another app = %d, want refusal", st)
	}
	rt.imageSigGate = nil
	rt.imageVerifyMode = ImageVerifyOff
	if st, _ := rt.enforceServiceImageSignature(ctx, store.DesiredService{Image: "app:1.0"}); st != 0 {
		t.Fatalf("off = %d, want pass", st)
	}
}

// A project level enforce policy gates update and deploy even when the boot policy is off.
func TestProjectSignaturePolicyGatesUpdateAndDeploy(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	_, pem := sigTestKey(t)
	rt.imageVerifier = &imagelife.Verifier{HTTP: &http.Client{Transport: &recordRoundTripper{}}}
	rt.imageSigGate = &imagesig.Gate{
		Policy: func(context.Context, string) (string, []string, error) {
			return imagesig.ModeEnforce, []string{pem}, nil
		},
	}
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	unsigned := "registry.example.com/team/app@sha256:" + strings.Repeat("c", 64)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"` + unsigned + `","port":3000}`},
		{http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"` + unsigned + `"}`},
	} {
		w := httptest.NewRecorder()
		rt.Handler().ServeHTTP(w, authedRequest(t, cookie, c.method, c.path, c.body))
		if w.Code != http.StatusConflict {
			t.Fatalf("%s %s = %d %s, want 409", c.method, c.path, w.Code, w.Body.String())
		}
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil || svc.Image != "levelrail/web:1" {
		t.Fatalf("image after refusals = %+v, %v", svc, err)
	}
	rows, err := rt.auditLog.ListAuditEntries(ctx, 20, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	refused := 0
	for _, e := range rows {
		if e.Action == auditActionImageSignatureChecked && strings.Contains(e.Detail, `"outcome":"blocked"`) {
			refused++
		}
	}
	if refused < 2 {
		t.Fatalf("refusal audit rows = %d, want at least 2", refused)
	}
}

func downRegistry(string, *docker.RegistryAuth, time.Duration) (imagesig.Registry, error) {
	return nil, errors.New("registry down")
}

// The project is passed with the candidate, so an unsaved app obeys its project, an
// Ed25519 only key set still enforces, and a failed lookup refuses.
func TestSignatureGateProjectPolicyForNewApps(t *testing.T) {
	rt, _ := newTestRouter(t)
	edPub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(edPub)
	if err != nil {
		t.Fatal(err)
	}
	edPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	rt.imageSigGate = &imagesig.Gate{
		Registry: downRegistry,
		Policy: func(ctx context.Context, app string) (string, []string, error) {
			if app == "broken" {
				return "", nil, errors.New("database is locked")
			}
			if imagesig.ProjectIDFrom(ctx) == "p-enforce" {
				return imagesig.ModeEnforce, []string{edPEM}, nil
			}
			return "", nil, nil
		},
	}
	ctx := context.Background()
	unsigned := "registry.example.com/team/app@sha256:" + strings.Repeat("d", 64)
	if st, _ := rt.enforceServiceImageSignature(ctx, store.DesiredService{Name: "fresh", ProjectID: "p-enforce", Image: unsigned}); st != http.StatusConflict {
		t.Fatalf("new app in an enforce project = %d, want 409", st)
	}
	if st, _ := rt.enforceServiceImageSignature(ctx, store.DesiredService{Name: "fresh", ProjectID: "p-other", Image: unsigned}); st != 0 {
		t.Fatalf("new app in a project without a policy = %d, want pass", st)
	}
	if st, msg := rt.enforceServiceImageSignature(ctx, store.DesiredService{Name: "broken", Image: unsigned}); st != http.StatusConflict || !strings.Contains(msg, "could not be read") {
		t.Fatalf("failed lookup = %d %q, want refusal", st, msg)
	}
	rows, err := rt.auditLog.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	blocked, unreadable := 0, 0
	for _, e := range rows {
		if e.Action == auditActionImageSignatureChecked && strings.Contains(e.Detail, `"outcome":"blocked"`) {
			blocked++
			if strings.Contains(e.Detail, `"reason":"policy_unreadable"`) {
				unreadable++
			}
		}
	}
	if blocked != 2 || unreadable != 1 {
		t.Fatalf("blocked audit rows = %d (policy_unreadable %d), want 2 and 1", blocked, unreadable)
	}
}

// Env enforce with an unusable key still refuses on API paths, matching the pipeline.
func TestSignatureGateEnvEnforceWithoutKeyRefuses(t *testing.T) {
	rt, _ := newTestRouter(t)
	WithImageVerifyIssue("", ImageVerifyEnforce)(rt)
	rt.imageSigGate = &imagesig.Gate{Registry: downRegistry, EnvMode: imagesig.ModeEnforce}
	unsigned := "registry.example.com/team/app@sha256:" + strings.Repeat("e", 64)
	if st, _ := rt.enforceServiceImageSignature(context.Background(), store.DesiredService{Name: "web", Image: unsigned}); st != http.StatusConflict {
		t.Fatalf("env enforce without a key = %d, want 409", st)
	}
	rt.imageSigGate = nil
	if st, _ := rt.enforceServiceImageSignature(context.Background(), store.DesiredService{Name: "web", Image: unsigned}); st != http.StatusConflict {
		t.Fatalf("requested enforce with no shared gate = %d, want 409", st)
	}
}

// A new compose service is gated with the project it is saved into, so a spoofed scope
// header naming a mode-off project cannot lift the instance level enforce.
func TestComposeSignatureIgnoresScopeHeader(t *testing.T) {
	rt, _ := newTestRouter(t)
	rt.imageSigGate = &imagesig.Gate{
		Registry:   downRegistry,
		GlobalMode: func(context.Context) string { return imagesig.ModeEnforce },
		Policy: func(ctx context.Context, _ string) (string, []string, error) {
			if imagesig.ProjectIDFrom(ctx) == "p-off" {
				return imagesig.ModeOff, nil, nil
			}
			return "", nil, nil
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/shop/compose", nil)
	req.Header.Set(scopeProjectHeader, "p-off")
	rec := httptest.NewRecorder()
	compose := []byte("services:\n  web:\n    image: registry.example.com/team/app@sha256:" + strings.Repeat("f", 64) + "\n")
	if _, ok := rt.lockedComposeDeploy(rec, req, "shop", compose, composeDeployOpts{noCaller: true}); ok || rec.Code != http.StatusConflict {
		t.Fatalf("compose with a spoofed scope header = %d ok=%v %s, want 409", rec.Code, ok, rec.Body)
	}
}

// A preview is judged by its parent's project, not the generated preview project.
func TestPreviewSignatureScopeUsesParentProject(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	if err := rt.apps.SaveDesiredService(ctx, store.DesiredService{Name: "shop-web", Image: "img:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	parent, err := rt.apps.GetDesiredService(ctx, "shop-web")
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := rt.previewSignatureScope(ctx, "shop", "shop-web")
	if err != nil {
		t.Fatal(err)
	}
	if got := imagesig.ProjectIDFrom(scoped); got != parent.ProjectID {
		t.Fatalf("preview scope project = %q, want parent %q", got, parent.ProjectID)
	}
	if got := imagesig.ProjectIDFrom(mustPreviewScope(t, rt, "none")); got != "" {
		t.Fatalf("unknown parent scope = %q, want instance mode", got)
	}
}

func mustPreviewScope(t *testing.T, rt *Router, name string) context.Context {
	t.Helper()
	ctx, err := rt.previewSignatureScope(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}
