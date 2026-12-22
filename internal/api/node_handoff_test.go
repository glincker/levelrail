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

func TestHandoffRepeatReleaseReissuesToSameReceiverOnly(t *testing.T) {
	a := newHandoffSide(t, "")
	b := newHandoffSide(t, "")
	pid := seedReleasable(t, a)
	ctx := context.Background()
	body := `{"to_key_id":"` + b.rt.ownKeyID() + `","confirm":"edge-1"}`
	release := func(body string) (int, signed.Release) {
		t.Helper()
		code, out := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", body)
		var res struct {
			Record signed.Release `json:"record"`
		}
		_ = json.Unmarshal([]byte(out), &res)
		return code, res.Record
	}
	hashOf := func(r signed.Release) string {
		h, _ := r.Hash()
		return h
	}
	code, first := release(body)
	if code != http.StatusOK {
		t.Fatalf("first release = %d", code)
	}
	code, again := release(body)
	if code != http.StatusOK || hashOf(again) != hashOf(first) {
		t.Fatalf("a live record must come back unchanged: %d", code)
	}
	if code, _ := release(`{"to_key_id":"` + strings.Repeat("cd", 8) + `","confirm":"edge-1"}`); code != http.StatusConflict {
		t.Fatalf("another receiver = %d, want 409", code)
	}

	state, err := a.db.GetNodeRelease(ctx, "node_1")
	if err != nil {
		t.Fatal(err)
	}
	stale, err := signed.BuildRelease(a.signer, a.rt.anchorKey.PublicKey, b.rt.ownKeyID(), "node_1", "edge-1", signed.MachineRef{Provider: "hostinger", MachineID: "101"}, time.Now().Add(-time.Hour), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(stale)
	state.Record = string(raw)
	if err := a.db.SaveNodeRelease(ctx, state); err != nil {
		t.Fatal(err)
	}
	code, fresh := release(body)
	if code != http.StatusOK || hashOf(fresh) == hashOf(stale) || hashOf(fresh) == hashOf(first) {
		t.Fatalf("an expired record must be replaced: %d", code)
	}

	if err := a.db.SetConnectionProfileHolder(ctx, pid, a.rt.ownKeyID()); err != nil {
		t.Fatal(err)
	}
	if code, _ := release(body); code != http.StatusConflict {
		t.Fatalf("release after the profile moved = %d, want 409", code)
	}
}

func TestHandoffClaimUsesProfileSSHSettings(t *testing.T) {
	p := store.ConnectionProfile{User: "deploy", Port: 2222}
	if got := withProfileSSH(adoptOptions{}, p); got.Username != "deploy" || got.Port != 2222 {
		t.Fatalf("saved settings ignored: %+v", got)
	}
	if got := withProfileSSH(adoptOptions{Username: "root", Port: 22}, p); got.Username != "root" || got.Port != 22 {
		t.Fatalf("explicit settings must win: %+v", got)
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

// claimSide is a receiver with the account, profile and trust a record claim needs.
func claimSide(t *testing.T, a handoffSide, fake *hostingerfake.Server) (handoffSide, string, string) {
	t.Helper()
	b := newHandoffSide(t, fake.URL)
	if code, body := b.do(t, http.MethodPost, "/api/v1/cloud-accounts", `{"provider":"hostinger","method":"api_token","token":"`+fake.Token+`","label":"main","verify":true,"id":"hostinger-main"}`); code != http.StatusCreated {
		t.Fatalf("account = %d %s", code, body)
	}
	_, body := b.do(t, http.MethodPost, "/api/v1/connection-profiles", handoffProfile)
	var bp connectionProfileWire
	_ = json.Unmarshal([]byte(body), &bp)
	profileStepUp(t, b.rt, b.cookie)
	if code, _ := b.do(t, http.MethodPost, "/api/v1/connection-profiles/trusted-instances", `{"publicKey":"`+a.rt.anchorKey.PublicKey+`","label":"old"}`); code != http.StatusCreated {
		t.Fatalf("trust = %d", code)
	}
	return b, bp.ID, "/api/v1/connection-profiles/" + bp.ID + "/claim"
}

func releaseRecord(t *testing.T, a handoffSide, to string) (int, signed.Release) {
	t.Helper()
	code, out := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", `{"to_key_id":"`+to+`","confirm":"edge-1"}`)
	var res struct {
		Record signed.Release `json:"record"`
	}
	_ = json.Unmarshal([]byte(out), &res)
	return code, res.Record
}

// expireSaved swaps the saved record for an expired one so the next release signs a new record.
func expireSaved(t *testing.T, a handoffSide) {
	t.Helper()
	state, err := a.db.GetNodeRelease(context.Background(), "node_1")
	if err != nil {
		t.Fatal(err)
	}
	state.Record = "{}"
	if err := a.db.SaveNodeRelease(context.Background(), state); err != nil {
		t.Fatal(err)
	}
}

func TestHandoffReissuedRecordOfClaimedReleaseRefused(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	a := newHandoffSide(t, "")
	seedReleasable(t, a)
	b, _, claim := claimSide(t, a, fake)
	_, first := releaseRecord(t, a, b.rt.ownKeyID())
	expireSaved(t, a)
	code, again := releaseRecord(t, a, b.rt.ownKeyID())
	firstHash, _ := first.Hash()
	againHash, _ := again.Hash()
	firstKey, _ := first.ClaimKey()
	againKey, _ := again.ClaimKey()
	if code != http.StatusOK || firstHash == againHash || firstKey != againKey {
		t.Fatalf("re-issue must be a new record of the same release: %d", code)
	}
	if fresh, err := b.db.UseReleaseRecordHash(context.Background(), firstKey); err != nil || !fresh {
		t.Fatalf("mark used = %v %v", fresh, err)
	}
	for _, rec := range []signed.Release{first, again} {
		raw, _ := json.Marshal(rec)
		body := `{"record":` + string(raw) + `,"host_key":"SHA256:` + strings.Repeat("A", 43) + `","control_plane_addr":"cp.example.com:8443"}`
		if code, out := b.do(t, http.MethodPost, claim, body); code != http.StatusConflict || !strings.Contains(out, "already used") {
			t.Fatalf("second use = %d %s, want 409", code, out)
		}
	}
}

func TestHandoffRecordClaimRefusesOtherHolder(t *testing.T) {
	fake := hostingerfake.New()
	defer fake.Close()
	a := newHandoffSide(t, "")
	seedReleasable(t, a)
	b, pid, claim := claimSide(t, a, fake)
	_, rec := releaseRecord(t, a, b.rt.ownKeyID())
	if err := b.db.SetConnectionProfileHolder(context.Background(), pid, strings.Repeat("ab", 8)); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(rec)
	if code, out := b.do(t, http.MethodPost, claim, `{"record":`+string(raw)+`}`); code != http.StatusConflict || !strings.Contains(out, "holds the profile") {
		t.Fatalf("holder mismatch = %d %s, want 409", code, out)
	}
}

func TestHandoffReissueRefusedAfterWindowOrRelink(t *testing.T) {
	a := newHandoffSide(t, "")
	b := newHandoffSide(t, "")
	seedReleasable(t, a)
	ctx := context.Background()
	if code, _ := releaseRecord(t, a, b.rt.ownKeyID()); code != http.StatusOK {
		t.Fatalf("release = %d", code)
	}
	state, err := a.db.GetNodeRelease(ctx, "node_1")
	if err != nil || state.FirstIssuedAt == "" || state.ReleaseID == "" {
		t.Fatalf("state = %+v %v", state, err)
	}
	seedNode(t, a.db, "node_2", "edge-2")
	if err := a.db.SaveNodeProviderLink(ctx, store.NodeProviderLink{NodeID: "node_2", AccountID: "hostinger-main", Provider: "hostinger", MachineID: "101"}); err != nil {
		t.Fatal(err)
	}
	if code, _ := releaseRecord(t, a, b.rt.ownKeyID()); code != http.StatusConflict {
		t.Fatalf("re-issue after the machine is linked again = %d, want 409", code)
	}
	if _, err := a.db.DeleteNodeProviderLink(ctx, "node_2"); err != nil {
		t.Fatal(err)
	}
	state.FirstIssuedAt = time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339)
	if err := a.db.SaveNodeRelease(ctx, state); err != nil {
		t.Fatal(err)
	}
	if code, _ := releaseRecord(t, a, b.rt.ownKeyID()); code != http.StatusConflict {
		t.Fatalf("re-issue after the window = %d, want 409", code)
	}
}

func TestHandoffReleaseKeepsNodeHoldingCopy(t *testing.T) {
	a := newHandoffSide(t, "")
	seedReleasable(t, a)
	seedNode(t, a.db, "node_2", "edge-2")
	ctx := context.Background()
	if err := a.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16", NodeID: "node_2"}); err != nil {
		t.Fatal(err)
	}
	if err := a.db.AddDatabaseCopy(ctx, "pg", "zone-a", "node_1", "zone-b"); err != nil {
		t.Fatal(err)
	}
	code, body := a.do(t, http.MethodPost, "/api/v1/nodes/node_1/release", `{"to_key_id":"`+strings.Repeat("ab", 8)+`","confirm":"edge-1"}`)
	if code != http.StatusConflict {
		t.Fatalf("release = %d %s, want 409", code, body)
	}
	if _, err := a.db.GetNodeProviderLink(ctx, "node_1"); err != nil {
		t.Fatalf("the provider link must stay: %v", err)
	}
}
