package addons

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

// publishVersion signs an index (root key rootPriv) listing lang-de at version and serves its pack.
func (e *fetchEnv) publishVersion(t *testing.T, seq int64, version string, rootPriv ed25519.PrivateKey, revoke bool) {
	t.Helper()
	man := langManifest(version, map[string][]byte{"common.json": []byte(fetchBody)})
	pack, err := EncodePack(Package{ManifestRaw: man, Files: map[string][]byte{"common.json": []byte(fetchBody)}})
	if err != nil {
		t.Fatal(err)
	}
	psum, msum := sha256.Sum256(pack), sha256.Sum256(man)
	ent := IndexEntry{
		ID: "lang-de", Kind: KindLanguage, Version: version, Publisher: "levelrail", PublisherKeyID: e.f.keyID,
		MinLevelrail: "1.5.15", ManifestSHA256: hex.EncodeToString(msum[:]), ManifestSig: SignManifest(e.f.pubPriv, man),
		PackSHA256: hex.EncodeToString(psum[:]), PackSize: int64(len(pack)), URLs: []string{"https://packs.example.test/pack"},
	}
	idx := Index{
		Version: 1, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Sequence: seq,
		PublisherKeys: []plugin.IndexKey{{KeyID: e.f.keyID, Name: "levelrail", PublicKey: base64.StdEncoding.EncodeToString(e.f.pub)}},
		Addons:        []IndexEntry{ent},
	}
	if revoke {
		idx.Revoked = []Revocation{{ID: "lang-de", Version: version, Reason: "withdrawn"}}
	}
	raw, err := SignIndex(rootPriv, idx)
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	e.index, e.pack, e.entry = raw, pack, ent
	e.mu.Unlock()
}

func (e *fetchEnv) installedVersion(t *testing.T) string {
	t.Helper()
	list, err := e.store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		return ""
	}
	return list[0].Version
}

func autoUpdateEnv(t *testing.T) *fetchEnv {
	t.Helper()
	e := newFetchEnv(t)
	e.point()
	idx, err := e.refresh(e.f.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "1.0.0", DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *fetchEnv) autoUpdate() (UpdateResult, error) {
	return e.client.AutoUpdate(context.Background(), e.store, "https://example.test/index", []ed25519.PublicKey{e.f.root}, Limits{IndexMaxAge: time.Hour})
}

func TestAutoUpdateInstallsNewerAndKeepsPrevious(t *testing.T) {
	e := autoUpdateEnv(t)
	e.publishVersion(t, 2, "1.1.0", e.f.rootPriv, false)
	res, err := e.autoUpdate()
	if err != nil || len(res.Updated) != 1 || res.Updated[0].To != "1.1.0" || res.Updated[0].From != "1.0.0" {
		t.Fatalf("update: %v %+v", err, res)
	}
	if got := e.installedVersion(t); got != "1.1.0" {
		t.Fatalf("current: %s", got)
	}
	back, err := e.store.Rollback(KindLanguage, "lang-de")
	if err != nil || back.Version != "1.0.0" {
		t.Fatalf("rollback: %v %+v", err, back)
	}
}

func TestAutoUpdateSkipsRevokedVersion(t *testing.T) {
	e := autoUpdateEnv(t)
	e.publishVersion(t, 2, "1.1.0", e.f.rootPriv, true)
	res, err := e.autoUpdate()
	if err != nil || len(res.Updated) != 0 {
		t.Fatalf("revoked must not install: %v %+v", err, res)
	}
	if got := e.installedVersion(t); got != "1.0.0" {
		t.Fatalf("current: %s", got)
	}
}

func TestAutoUpdateVerificationFailureLeavesInstalled(t *testing.T) {
	e := autoUpdateEnv(t)
	_, otherRoot, _ := ed25519.GenerateKey(nil)
	e.publishVersion(t, 2, "1.1.0", otherRoot, false)
	if _, err := e.autoUpdate(); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("bad root: %v", err)
	}
	if got := e.installedVersion(t); got != "1.0.0" {
		t.Fatalf("current: %s", got)
	}
}

func TestAutoUpdateRefusesStaleSequence(t *testing.T) {
	e := autoUpdateEnv(t)
	e.publishVersion(t, 5, "1.0.0", e.f.rootPriv, false)
	if _, err := e.autoUpdate(); err != nil {
		t.Fatalf("same version at newer sequence: %v", err)
	}
	e.publishVersion(t, 3, "1.1.0", e.f.rootPriv, false)
	if _, err := e.autoUpdate(); err == nil {
		t.Fatal("a replayed older sequence must be refused")
	}
	if got := e.installedVersion(t); got != "1.0.0" {
		t.Fatalf("current: %s", got)
	}
}
