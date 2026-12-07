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
	"github.com/glincker/levelrail/internal/connprofile/signed"
	"github.com/glincker/levelrail/internal/edsig"
	"github.com/glincker/levelrail/internal/provision/hostingerfake"
	"github.com/glincker/levelrail/internal/store"
)

type handoffSide struct {
	rt     *Router
	cookie *http.Cookie
	db     *store.DB
	signer profileTestSigner
}

func newHandoffSide(t *testing.T, base string) handoffSide {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(newFakeNodeProviderSecrets()),
		Option(func(rt *Router) { rt.hostingerTestBase = base }))
	s := profileTestSigner{pub: pub, priv: priv}
	rt.receiptSigner = s
	rt.anchorKey = &auditanchor.KeyInfo{Algorithm: "ed25519", KeyID: edsig.KeyIDOf(pub), PublicKey: base64.StdEncoding.EncodeToString(pub), Fingerprint: edsig.FingerprintOf(pub), InstallID: profileTestInstall}
	return handoffSide{rt: rt, cookie: loginTestSession(t, rt, db), db: db, signer: s}
}

func (h handoffSide) do(t *testing.T, method, path, body string) (int, string) {
	t.Helper()
	return teamDo(t, h.rt, method, path, body, withCookie(h.cookie))
}

const handoffProfile = `{"name":"edge-1","provider":"hostinger","accountId":"hostinger-main","machineId":"101","host":"192.0.2.10"}`

// seedReleasable creates a node, its link and its profile on the releasing side and returns the profile id.
func seedReleasable(t *testing.T, h handoffSide) string {
	t.Helper()
	seedNode(t, h.db, "node_1", "edge-1")
	code, body := h.do(t, http.MethodPost, "/api/v1/connection-profiles", handoffProfile)
	if code != http.StatusCreated {
		t.Fatalf("profile = %d %s", code, body)
	}
	var p connectionProfileWire
	_ = json.Unmarshal([]byte(body), &p)
	if err := h.db.SaveNodeProviderLink(context.Background(), store.NodeProviderLink{NodeID: "node_1", AccountID: "hostinger-main", Provider: "hostinger", MachineID: "101", ProfileID: p.ID}); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestHandoffReleaseNeedsTypedNameAndPerson(t *testing.T) {
	a := newHandoffSide(t, "")
	seedReleasable(t, a)
	to := strings.Repeat("ab", 8)
	if code, _ := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", `{"to_key_id":"`+to+`","confirm":"wrong"}`); code != http.StatusBadRequest {
		t.Fatalf("wrong confirm = %d, want 400", code)
	}
	if code, _ := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", `{"to_key_id":"`+a.rt.ownKeyID()+`","confirm":"edge-1"}`); code != http.StatusBadRequest {
		t.Fatalf("release to self = %d, want 400", code)
	}
	owner := store.User{ID: "user_rel", Email: "rel@example.com", DisplayName: "O", Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}
	if err := a.db.CreateUser(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	if err := a.db.SaveAPIToken(context.Background(), store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("rel-agent"), Abilities: []string{AbilityRoot}, OwnerUserID: owner.ID, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/nodes/node_1/release", strings.NewReader(`{"to_key_id":"`+to+`","confirm":"edge-1"}`))
	req.Header.Set("Authorization", "Bearer rel-agent")
	rec := httptest.NewRecorder()
	a.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("agent release = %d, want 403", rec.Code)
	}
}

func TestHandoffReleaseRevokesClearsLinkAndSetsHolder(t *testing.T) {
	a := newHandoffSide(t, "")
	b := newHandoffSide(t, "")
	pid := seedReleasable(t, a)
	code, body := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", `{"to_key_id":"`+b.rt.ownKeyID()+`","confirm":"edge-1"}`)
	if code != http.StatusOK {
		t.Fatalf("release = %d %s", code, body)
	}
	var out struct {
		Record json.RawMessage `json:"record"`
		ToKey  string          `json:"to_key_id"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.ToKey != b.rt.ownKeyID() || len(out.Record) == 0 {
		t.Fatalf("response = %s", body)
	}
	if strings.Contains(body, "PRIVATE KEY") {
		t.Fatal("the response carried key material")
	}
	if _, err := a.db.GetNodeProviderLink(context.Background(), "node_1"); err == nil {
		t.Fatal("the provider link must be cleared")
	}
	n, err := a.db.GetNode(context.Background(), "node_1")
	if err != nil || n.CertRevokedAt == nil || n.Schedulable {
		t.Fatalf("node must be cordoned with a revoked certificate: %+v %v", n, err)
	}
	p, err := a.db.GetConnectionProfile(context.Background(), pid)
	if err != nil || p.Holder != b.rt.ownKeyID() {
		t.Fatalf("holder = %q %v", p.Holder, err)
	}
	if _, body := a.do(t, http.MethodGet, "/api/v1/connection-profiles/"+pid, ""); !strings.Contains(body, `"heldBy":"remote"`) {
		t.Fatalf("profile must show a remote holder: %s", body)
	}
}

func TestHandoffClaimRejectsBadRecords(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	a := newHandoffSide(t, "")
	b := newHandoffSide(t, fake.URL)
	seedReleasable(t, a)
	if code, body := b.do(t, http.MethodPost, "/api/v1/cloud-accounts", `{"provider":"hostinger","method":"api_token","token":"`+fake.Token+`","label":"main","verify":true,"id":"hostinger-main"}`); code != http.StatusCreated {
		t.Fatalf("account = %d %s", code, body)
	}
	code, body := b.do(t, http.MethodPost, "/api/v1/connection-profiles", handoffProfile)
	if code != http.StatusCreated {
		t.Fatalf("profile = %d %s", code, body)
	}
	var bp connectionProfileWire
	_ = json.Unmarshal([]byte(body), &bp)
	claim := "/api/v1/connection-profiles/" + bp.ID + "/claim"

	_, rel := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", `{"to_key_id":"`+b.rt.ownKeyID()+`","confirm":"edge-1"}`)
	var out struct {
		Record json.RawMessage `json:"record"`
	}
	_ = json.Unmarshal([]byte(rel), &out)
	withHost := `{"record":` + string(out.Record) + `,"host_key":"SHA256:` + strings.Repeat("A", 43) + `","control_plane_addr":"cp.example.com:8443"}`

	if code, _ := b.do(t, http.MethodPost, claim, `{"record":`+string(out.Record)+`}`); code != http.StatusForbidden {
		t.Fatalf("untrusted signer = %d, want 403", code)
	}
	profileStepUp(t, b.rt, b.cookie)
	if code, _ := b.do(t, http.MethodPost, "/api/v1/connection-profiles/trusted-instances", `{"publicKey":"`+a.rt.anchorKey.PublicKey+`","label":"old"}`); code != http.StatusCreated {
		t.Fatalf("trust = %d", code)
	}
	tampered := strings.Replace(string(out.Record), `"nodeName":"edge-1"`, `"nodeName":"edge-9"`, 1)
	if tampered == string(out.Record) {
		t.Fatal("tamper did not change the record")
	}
	if code, _ := b.do(t, http.MethodPost, claim, `{"record":`+tampered+`}`); code == http.StatusOK || code == http.StatusAccepted {
		t.Fatalf("tampered record accepted = %d", code)
	}

	stale, err := signed.BuildRelease(a.signer, a.rt.anchorKey.PublicKey, b.rt.ownKeyID(), "node_1", "edge-1", signed.MachineRef{Provider: "hostinger", MachineID: "101"}, time.Now().Add(-time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := json.Marshal(stale)
	if code, _ := b.do(t, http.MethodPost, claim, `{"record":`+string(enc)+`}`); code != http.StatusGone {
		t.Fatalf("expired = %d, want 410", code)
	}
	other, _ := signed.BuildRelease(a.signer, a.rt.anchorKey.PublicKey, strings.Repeat("cd", 8), "node_1", "edge-1", signed.MachineRef{Provider: "hostinger", MachineID: "101"}, time.Now(), time.Minute)
	enc, _ = json.Marshal(other)
	if code, _ := b.do(t, http.MethodPost, claim, `{"record":`+string(enc)+`}`); code != http.StatusForbidden {
		t.Fatalf("other instance = %d, want 403", code)
	}
	wrong, _ := signed.BuildRelease(a.signer, a.rt.anchorKey.PublicKey, b.rt.ownKeyID(), "node_1", "edge-1", signed.MachineRef{Provider: "hostinger", MachineID: "999"}, time.Now(), time.Minute)
	enc, _ = json.Marshal(wrong)
	if code, _ := b.do(t, http.MethodPost, claim, `{"record":`+string(enc)+`}`); code != http.StatusConflict {
		t.Fatalf("other machine = %d, want 409", code)
	}

	rec, err := signed.ParseRelease(out.Record, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := rec.Hash()
	if fresh, err := b.db.UseReleaseRecordHash(context.Background(), hash); err != nil || !fresh {
		t.Fatalf("mark used = %v %v", fresh, err)
	}
	if code, body := b.do(t, http.MethodPost, claim, withHost); code != http.StatusConflict || !strings.Contains(body, "already used") {
		t.Fatalf("replay = %d %s, want 409", code, body)
	}
}

func TestHandoffClaimForceNeedsNodeNameAndOneMode(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	b := newHandoffSide(t, fake.URL)
	if code, body := b.do(t, http.MethodPost, "/api/v1/cloud-accounts", `{"provider":"hostinger","method":"api_token","token":"`+fake.Token+`","label":"main","verify":true,"id":"hostinger-main"}`); code != http.StatusCreated {
		t.Fatalf("account = %d %s", code, body)
	}
	_, body := b.do(t, http.MethodPost, "/api/v1/connection-profiles", handoffProfile)
	var bp connectionProfileWire
	_ = json.Unmarshal([]byte(body), &bp)
	claim := "/api/v1/connection-profiles/" + bp.ID + "/claim"
	if code, _ := b.do(t, http.MethodPost, claim, `{"force":true}`); code != http.StatusBadRequest {
		t.Fatalf("force without node name = %d, want 400", code)
	}
	if code, _ := b.do(t, http.MethodPost, claim, `{}`); code != http.StatusBadRequest {
		t.Fatalf("neither record nor force = %d, want 400", code)
	}
	if code, _ := b.do(t, http.MethodPost, claim, `{"force":true,"node_name":"edge-1","record":{"format":"node-release"}}`); code != http.StatusBadRequest {
		t.Fatalf("both modes = %d, want 400", code)
	}
}

func TestHandoffSecondReleaseIsConflict(t *testing.T) {
	a := newHandoffSide(t, "")
	b := newHandoffSide(t, "")
	seedReleasable(t, a)
	body := `{"to_key_id":"` + b.rt.ownKeyID() + `","confirm":"edge-1"}`
	if code, out := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", body); code != http.StatusOK {
		t.Fatalf("first release = %d %s", code, out)
	}
	if code, _ := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", body); code != http.StatusConflict {
		t.Fatalf("second release = %d, want 409", code)
	}
}

func TestHandoffForceClaimNeedsAckForOtherHolder(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	b := newHandoffSide(t, fake.URL)
	if code, body := b.do(t, http.MethodPost, "/api/v1/cloud-accounts", `{"provider":"hostinger","method":"api_token","token":"`+fake.Token+`","label":"main","verify":true,"id":"hostinger-main"}`); code != http.StatusCreated {
		t.Fatalf("account = %d %s", code, body)
	}
	_, body := b.do(t, http.MethodPost, "/api/v1/connection-profiles", handoffProfile)
	var bp connectionProfileWire
	_ = json.Unmarshal([]byte(body), &bp)
	if err := b.db.SetConnectionProfileHolder(context.Background(), bp.ID, strings.Repeat("ab", 8)); err != nil {
		t.Fatal(err)
	}
	claim := "/api/v1/connection-profiles/" + bp.ID + "/claim"
	if code, _ := b.do(t, http.MethodPost, claim, `{"force":true,"node_name":"edge-1"}`); code != http.StatusConflict {
		t.Fatalf("force over another holder = %d, want 409", code)
	}
}
