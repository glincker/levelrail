package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/auditanchor"
	"github.com/glincker/levelrail/internal/edsig"
	"github.com/glincker/levelrail/internal/store"
)

type profileTestSigner struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
}

const profileTestInstall = "0123456789abcdef0123456789abcdef"

func (s profileTestSigner) SignDomain(domain string, body []byte) (string, string, string, error) {
	msg, err := edsig.DomainMessage(domain, profileTestInstall, body)
	if err != nil {
		return "", "", "", err
	}
	return edsig.KeyIDOf(s.pub), profileTestInstall, base64.StdEncoding.EncodeToString(ed25519.Sign(s.priv, msg)), nil
}

func profileRouter(t *testing.T) (*Router, *http.Cookie, *fakeNodeProviderSecrets, *store.DB) {
	t.Helper()
	sealWorkFactor = 10
	t.Cleanup(func() { sealWorkFactor = 0 })
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	secrets := newFakeNodeProviderSecrets()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(secrets))
	rt.receiptSigner = profileTestSigner{pub: pub, priv: priv}
	rt.anchorKey = &auditanchor.KeyInfo{Algorithm: "ed25519", KeyID: edsig.KeyIDOf(pub), PublicKey: base64.StdEncoding.EncodeToString(pub), Fingerprint: edsig.FingerprintOf(pub), InstallID: profileTestInstall}
	return rt, loginTestSession(t, rt, db), secrets, db
}

func profileStepUp(t *testing.T, rt *Router, cookie *http.Cookie) {
	t.Helper()
	body := `{"password":"` + testAdminPassword + `","action":"manage","app":"` + profileStepUpApp + `"}`
	if rec := serveMobile(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/auth/step-up", body)); rec.Code != http.StatusOK {
		t.Fatalf("step-up = %d %s", rec.Code, rec.Body.String())
	}
}

const profileBody = `{"name":"edge-1","host":"203.0.113.9","provider":"hostinger","accountId":"acc1","machineId":"42","credentialName":"hostinger-main","labels":{"pool":"edge"}}`

func TestConnectionProfilesCrudAndSecretRejection(t *testing.T) {
	rt, cookie, _, _ := profileRouter(t)
	code, body := teamDo(t, rt, http.MethodPost, "/api/v1/connection-profiles", profileBody, withCookie(cookie))
	if code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	var created connectionProfileWire
	if err := json.Unmarshal([]byte(body), &created); err != nil || created.Port != 22 {
		t.Fatalf("created = %+v %v", created, err)
	}
	if code, _ := teamDo(t, rt, http.MethodPost, "/api/v1/connection-profiles", profileBody, withCookie(cookie)); code != http.StatusConflict {
		t.Fatalf("duplicate name = %d", code)
	}
	bad := `{"name":"leaky","host":"203.0.113.9","labels":{"note":"password=hunter2"}}`
	if code, _ := teamDo(t, rt, http.MethodPost, "/api/v1/connection-profiles", bad, withCookie(cookie)); code != http.StatusBadRequest {
		t.Fatalf("secret shaped label = %d, want 400", code)
	}
	if code, body := teamDo(t, rt, http.MethodPatch, "/api/v1/connection-profiles/"+created.ID, `{"host":"203.0.113.10"}`, withCookie(cookie)); code != http.StatusOK || !strings.Contains(body, "203.0.113.10") {
		t.Fatalf("patch = %d %s", code, body)
	}
	if code, body := teamDo(t, rt, http.MethodGet, "/api/v1/connection-profiles", "", withCookie(cookie)); code != http.StatusOK || !strings.Contains(body, `"credentialStatus":"missing"`) {
		t.Fatalf("list = %d %s", code, body)
	}
	if code, _ := teamDo(t, rt, http.MethodDelete, "/api/v1/connection-profiles/"+created.ID, "", withCookie(cookie)); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
}

func TestConnectionProfilesSignedBundleImportNeedsTrust(t *testing.T) {
	src, srcCookie, _, _ := profileRouter(t)
	if code, body := teamDo(t, src, http.MethodPost, "/api/v1/connection-profiles", profileBody, withCookie(srcCookie)); code != http.StatusCreated {
		t.Fatalf("create = %d %s", code, body)
	}
	code, bundle := teamDo(t, src, http.MethodGet, "/api/v1/connection-profiles/export", "", withCookie(srcCookie))
	if code != http.StatusOK {
		t.Fatalf("export = %d %s", code, bundle)
	}
	dst, dstCookie, _, _ := profileRouter(t)
	var signed struct{ KeyID string }
	_ = json.Unmarshal([]byte(bundle), &signed)

	_, body := teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", `{"bundle":`+bundle+`}`, withCookie(dstCookie))
	if !strings.Contains(body, `"status":"untrusted"`) || !strings.Contains(body, `"imported":false`) {
		t.Fatalf("an unknown signer must not import: %s", body)
	}
	tampered := strings.Replace(bundle, "203.0.113.9", "203.0.113.99", 1)
	if code, _ := teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", `{"bundle":`+tampered+`}`, withCookie(dstCookie)); code != http.StatusBadRequest {
		t.Fatalf("tampered bundle = %d, want 400", code)
	}
	trustReq := `{"bundle":` + bundle + `,"trustKeyId":"` + signed.KeyID + `","label":"first"}`
	if code, _ := teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", trustReq, withCookie(dstCookie)); code != http.StatusForbidden {
		t.Fatalf("trust without step-up = %d, want 403", code)
	}
	if _, list := teamDo(t, dst, http.MethodGet, "/api/v1/connection-profiles/trusted-instances", "", withCookie(dstCookie)); strings.Contains(list, signed.KeyID) {
		t.Fatal("a refused trust must not save the key")
	}
	profileStepUp(t, dst, dstCookie)
	_, body = teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", trustReq, withCookie(dstCookie))
	if !strings.Contains(body, `"imported":true`) || !strings.Contains(body, `"created":["edge-1"]`) {
		t.Fatalf("trusted import: %s", body)
	}
	_, body = teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", `{"bundle":`+bundle+`}`, withCookie(dstCookie))
	if !strings.Contains(body, `"status":"trusted"`) || !strings.Contains(body, `"skipped":["edge-1"]`) {
		t.Fatalf("second import must skip an existing name and recognise the signer: %s", body)
	}
	if _, body = teamDo(t, dst, http.MethodGet, "/api/v1/connection-profiles/trusted-instances", "", withCookie(dstCookie)); !strings.Contains(body, signed.KeyID) {
		t.Fatalf("trusted list: %s", body)
	}
}

func TestConnectionProfilesSealedExportNeedsStepUpAndCarriesSecret(t *testing.T) {
	src, srcCookie, srcSecrets, _ := profileRouter(t)
	teamDo(t, src, http.MethodPost, "/api/v1/connection-profiles", profileBody, withCookie(srcCookie))
	srcSecrets.values[profileCredentialService+"hostinger-main/"+profileCredentialEnv] = "tok-fake"
	req := `{"passphrase":"a long enough pass phrase"}`
	if code, _ := teamDo(t, src, http.MethodPost, "/api/v1/connection-profiles/export/sealed", req, withCookie(srcCookie)); code != http.StatusForbidden {
		t.Fatalf("sealed export without step-up = %d, want 403", code)
	}
	profileStepUp(t, src, srcCookie)
	if code, _ := teamDo(t, src, http.MethodPost, "/api/v1/connection-profiles/export/sealed", `{"passphrase":"short"}`, withCookie(srcCookie)); code != http.StatusBadRequest {
		t.Fatalf("short passphrase = %d, want 400", code)
	}
	code, resp := teamDo(t, src, http.MethodPost, "/api/v1/connection-profiles/export/sealed", req, withCookie(srcCookie))
	if code != http.StatusOK || strings.Contains(resp, "tok-fake") {
		t.Fatalf("sealed export = %d %s", code, resp)
	}
	var out struct{ Sealed, KeyID string }
	_ = json.Unmarshal([]byte(resp), &out)

	dst, dstCookie, dstSecrets, _ := profileRouter(t)
	imp, _ := json.Marshal(map[string]any{"sealed": out.Sealed, "passphrase": "a long enough pass phrase", "trustKeyId": out.KeyID})
	if code, _ := teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", string(imp), withCookie(dstCookie)); code != http.StatusForbidden {
		t.Fatalf("sealed import without step-up = %d, want 403", code)
	}
	if len(dstSecrets.values) != 0 {
		t.Fatal("no credential may be stored before step-up")
	}
	profileStepUp(t, dst, dstCookie)
	code, resp = teamDo(t, dst, http.MethodPost, "/api/v1/connection-profiles/import", string(imp), withCookie(dstCookie))
	if code != http.StatusOK || !strings.Contains(resp, `"secretsStored":["hostinger-main"]`) {
		t.Fatalf("sealed import = %d %s", code, resp)
	}
	if dstSecrets.values[profileCredentialService+"hostinger-main/"+profileCredentialEnv] != "tok-fake" {
		t.Fatal("the carried credential was not stored under its name")
	}
}

func TestConnectionProfilesRefuseAgentsOnSealedExportAndTrust(t *testing.T) {
	rt, _, _, db := profileRouter(t)
	ctx := context.Background()
	owner := store.User{ID: "user_prof", Email: "prof@example.com", DisplayName: "O", Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}
	if err := db.CreateUser(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("prof-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/connection-profiles/export/sealed", `{"passphrase":"a long enough pass phrase"}`},
		{http.MethodPost, "/api/v1/connection-profiles/trusted-instances", `{"publicKey":"x"}`},
		{http.MethodDelete, "/api/v1/connection-profiles/trusted-instances/abc", ""},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer prof-agent")
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("agent %s %s = %d %s, want 403", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestConnectionProfilesHostKeyAndHostAreGuarded(t *testing.T) {
	rt, cookie, _, _ := profileRouter(t)
	code, body := teamDo(t, rt, http.MethodPost, "/api/v1/connection-profiles", profileBody, withCookie(cookie))
	var created connectionProfileWire
	if code != http.StatusCreated || json.Unmarshal([]byte(body), &created) != nil {
		t.Fatalf("create = %d %s", code, body)
	}
	fp := `{"hostKeyFingerprint":"SHA256:` + strings.Repeat("A", 43) + `"}`
	if code, _ := teamDo(t, rt, http.MethodPatch, "/api/v1/connection-profiles/"+created.ID, fp, withCookie(cookie)); code != http.StatusForbidden {
		t.Fatalf("host key patch without step-up = %d, want 403", code)
	}
	_, bundle := teamDo(t, rt, http.MethodGet, "/api/v1/connection-profiles/export", "", withCookie(cookie))
	profileStepUp(t, rt, cookie)
	if code, body := teamDo(t, rt, http.MethodPatch, "/api/v1/connection-profiles/"+created.ID, fp, withCookie(cookie)); code != http.StatusOK {
		t.Fatalf("host key patch with step-up = %d %s", code, body)
	}
	// An overwrite import that would swap the host is skipped, not applied.
	_, body = teamDo(t, rt, http.MethodPost, "/api/v1/connection-profiles/import", `{"bundle":`+bundle+`,"overwrite":true}`, withCookie(cookie))
	if !strings.Contains(body, `"updated":[]`) || !strings.Contains(body, `"skipped":["edge-1"]`) {
		t.Fatalf("overwrite changing the host key must be skipped: %s", body)
	}
}
