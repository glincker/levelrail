package addons

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

type fixture struct {
	root, pub ed25519.PublicKey
	rootPriv  ed25519.PrivateKey
	pubPriv   ed25519.PrivateKey
	keyID     string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	rp, rpriv, _ := ed25519.GenerateKey(nil)
	pp, ppriv, _ := ed25519.GenerateKey(nil)
	return fixture{root: rp, rootPriv: rpriv, pub: pp, pubPriv: ppriv, keyID: plugin.Fingerprint(pp)}
}

func langManifest(version string, files map[string][]byte) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "api_version: 1\nid: lang-de\nkind: language\nversion: %s\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: de, dir: ltr }\nfiles:\n", version)
	for p, d := range files {
		sum := sha256.Sum256(d)
		fmt.Fprintf(&b, "  - { path: %s, sha256: \"%s\", size: %d }\n", p, hex.EncodeToString(sum[:]), len(d))
	}
	return []byte(b.String())
}

func (f fixture) index(t *testing.T, seq int64, manifest []byte, version string) (Index, IndexEntry) {
	t.Helper()
	sum := sha256.Sum256(manifest)
	e := IndexEntry{
		ID: "lang-de", Kind: KindLanguage, Version: version, Publisher: "levelrail", PublisherKeyID: f.keyID,
		MinLevelrail: "1.5.15", ManifestSHA256: hex.EncodeToString(sum[:]), ManifestSig: SignManifest(f.pubPriv, manifest),
		PackSHA256: strings.Repeat("a", 64), PackSize: 100, URLs: []string{"https://example.com/p.tgz"},
	}
	idx := Index{
		Version: 1, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Sequence: seq,
		PublisherKeys: []plugin.IndexKey{{KeyID: f.keyID, Name: "levelrail", PublicKey: base64.StdEncoding.EncodeToString(f.pub)}},
		Addons:        []IndexEntry{e},
	}
	return idx, e
}

func installV(t *testing.T, f fixture, s *Store, version string) (Installed, error) {
	t.Helper()
	files := map[string][]byte{"common.json": []byte(`{"a":"b"}`)}
	man := langManifest(version, files)
	idx, e := f.index(t, 1, man, version)
	v, err := idx.Verify(e, man)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	return s.Install(v, Package{ManifestRaw: man, Files: files})
}

func TestManifestRejectsTraversalKindAndExtensions(t *testing.T) {
	d := []byte(`{"a":"b"}`)
	sum := sha256.Sum256(d)
	h := hex.EncodeToString(sum[:])
	mk := func(kind, entry, path string) []byte {
		return []byte(fmt.Sprintf("api_version: 1\nid: pack-x\nkind: %s\nversion: 1.0.0\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: %s\nfiles:\n  - { path: %q, sha256: \"%s\", size: %d }\n", kind, entry, path, h, len(d)))
	}
	lang := "{ locale: de, dir: ltr }"
	for _, p := range []string{"../x.json", "/etc/x.json", "a/../b.json", "a\\b.json", ".hidden.json", "c:x.json", "a//b.json", "x.js", "x.html", "x.svg", "x.wasm", "x.css", "x.sh"} {
		_, err := ParseManifest(mk("language", lang, p), DefaultLimits())
		if !errors.Is(err, ErrUnsafePath) {
			t.Errorf("path %q: want ErrUnsafePath, got %v", p, err)
		}
	}
	if _, err := ParseManifest(mk("integration", lang, "common.json"), DefaultLimits()); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := ParseManifest(mk("notification_channel", lang, "common.json"), DefaultLimits()); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("code kind must be refused: %v", err)
	}
	if _, err := ParseManifest(mk("language", "{ locale: \"../de\", dir: ltr }", "common.json"), DefaultLimits()); !errors.Is(err, ErrManifest) {
		t.Errorf("bad locale: %v", err)
	}
	if _, err := ParseManifest(mk("language", lang, "sub/common.json"), DefaultLimits()); !errors.Is(err, ErrUnsafePath) {
		t.Errorf("language subdir: %v", err)
	}
	if _, err := ParseManifest(mk("language", "{ locale: de, dir: ltr, image: x.png }", "common.json"), DefaultLimits()); !errors.Is(err, ErrManifest) {
		t.Errorf("foreign entry field: %v", err)
	}
	m, err := ParseManifest(mk("language", lang, "common.json"), DefaultLimits())
	if err != nil || m.Entry.Locale != "de" {
		t.Fatalf("valid manifest refused: %v", err)
	}
	// An operator allow list cannot widen past the per kind and hard deny sets.
	lim := DefaultLimits()
	lim.AllowedExt = append(lim.AllowedExt, ".js", ".svg")
	if _, err := ParseManifest(mk("language", lang, "x.js"), lim); !errors.Is(err, ErrUnsafePath) {
		t.Errorf("allow list must not widen: %v", err)
	}
}

func TestManifestOversize(t *testing.T) {
	d := []byte(`{}`)
	sum := sha256.Sum256(d)
	body := fmt.Sprintf("api_version: 1\nid: lang-de\nkind: language\nversion: 1.0.0\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: de, dir: ltr }\nfiles:\n  - { path: common.json, sha256: \"%s\", size: 9999999999 }\n", hex.EncodeToString(sum[:]))
	if _, err := ParseManifest([]byte(body), DefaultLimits()); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize file: %v", err)
	}
	lim := DefaultLimits()
	lim.MaxPackBytes = 10
	body = strings.Replace(body, "9999999999", "50", 1)
	if _, err := ParseManifest([]byte(body), lim); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize pack: %v", err)
	}
	if _, err := ParseManifest(make([]byte, maxManifestBytes+1), DefaultLimits()); !errors.Is(err, ErrManifest) {
		t.Errorf("oversize manifest: %v", err)
	}
}

func TestThemeTokensRejectInjection(t *testing.T) {
	m := Manifest{Kind: KindTheme, Entry: Entry{Tokens: "tokens.json"}}
	ok := []byte(`{"bg":"#112233","radius":"8px","fg":"oklch(0.2 0.1 120)"}`)
	f := File{Path: "tokens.json"}
	set := func(b []byte) File {
		sum := sha256.Sum256(b)
		f.SHA256, f.Size = hex.EncodeToString(sum[:]), int64(len(b))
		return f
	}
	if err := m.VerifyFile(set(ok), ok); err != nil {
		t.Fatalf("valid tokens refused: %v", err)
	}
	for _, bad := range []string{`{"bg":"url(http://x)"}`, `{"bg":"red; } body { x"}`, `{"Bad Name":"#fff"}`, `{"bg":"@import x"}`, `[1]`} {
		if err := m.VerifyFile(set([]byte(bad)), []byte(bad)); !errors.Is(err, ErrContent) {
			t.Errorf("%s: want ErrContent, got %v", bad, err)
		}
	}
}

func TestIndexBadSignatureReplayAndFormat(t *testing.T) {
	f := newFixture(t)
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{}`)})
	idx, _ := f.index(t, 5, man, "1.0.0")
	raw, err := SignIndex(f.rootPriv, idx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParseIndex(raw, f.root, IndexState{}, Limits{}, time.Now()); err != nil {
		t.Fatalf("valid index refused: %v", err)
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, _, err := ParseIndex(raw, other, IndexState{}, Limits{}, time.Now()); !errors.Is(err, plugin.ErrIndexSignature) {
		t.Errorf("wrong root: %v", err)
	}
	if _, _, err := ParseIndex(append(raw, make([]byte, maxIndexBytes)...), f.root, IndexState{}, Limits{}, time.Now()); !errors.Is(err, plugin.ErrIndexTooLarge) {
		t.Errorf("oversize: %v", err)
	}
	// A plugin catalog envelope must not verify as an add-on index.
	payload := []byte(`{}`)
	pe, _ := plugin.SignEnvelope(f.rootPriv, "marketplace-index-v1", payload)
	if _, _, err := ParseIndex(pe, f.root, IndexState{}, Limits{}, time.Now()); !errors.Is(err, plugin.ErrIndexFormat) {
		t.Errorf("cross format: %v", err)
	}
}

func TestIndexUnknownKindRefused(t *testing.T) {
	f := newFixture(t)
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{}`)})
	idx, _ := f.index(t, 1, man, "1.0.0")
	idx.Addons[0].Kind = "dns_provider"
	if _, err := SignIndex(f.rootPriv, idx); !errors.Is(err, ErrUnknownKind) {
		t.Errorf("unknown kind in index: %v", err)
	}
}

func TestVerifyFailsClosed(t *testing.T) {
	f := newFixture(t)
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{}`)})
	idx, e := f.index(t, 1, man, "1.0.0")
	if _, err := idx.Verify(e, man); err != nil {
		t.Fatalf("valid: %v", err)
	}
	if _, err := idx.Verify(e, append([]byte{}, append(man, '\n')...)); !errors.Is(err, ErrHash) {
		t.Errorf("tampered manifest: %v", err)
	}
	_, other, _ := ed25519.GenerateKey(nil)
	bad := e
	bad.ManifestSig = SignManifest(other, man)
	idx.Addons[0] = bad
	if _, err := idx.Verify(bad, man); !errors.Is(err, ErrBadSignature) {
		t.Errorf("bad signature: %v", err)
	}
	bad = e
	bad.PublisherKeyID = "ed25519:nope"
	idx.Addons[0] = bad
	if _, err := idx.Verify(bad, man); !errors.Is(err, ErrUntrustedKey) {
		t.Errorf("untrusted key: %v", err)
	}
	idx.Addons[0] = e
	idx.Revoked = []Revocation{{ID: "lang-de", Version: "1.0.0", Reason: "bad"}}
	if _, err := idx.Verify(e, man); !errors.Is(err, ErrRevoked) {
		t.Errorf("revoked: %v", err)
	}
}

func TestOfflineVerify(t *testing.T) {
	f := newFixture(t)
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{}`)})
	keys := []plugin.TrustedKey{{KeyID: f.keyID, PublicKey: base64.StdEncoding.EncodeToString(f.pub)}}
	if _, err := VerifyOffline(keys, f.keyID, man, SignManifest(f.pubPriv, man), nil); err != nil {
		t.Fatalf("valid offline: %v", err)
	}
	if _, err := VerifyOffline(nil, f.keyID, man, SignManifest(f.pubPriv, man), nil); !errors.Is(err, ErrUntrustedKey) {
		t.Errorf("empty trust list: %v", err)
	}
}

func TestInstallBadHashAndMissingFile(t *testing.T) {
	f := newFixture(t)
	s, err := NewStore(t.TempDir(), 2, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"common.json": []byte(`{"a":"b"}`)}
	man := langManifest("1.0.0", files)
	idx, e := f.index(t, 1, man, "1.0.0")
	v, _ := idx.Verify(e, man)
	if _, err := s.Install(v, Package{ManifestRaw: man, Files: map[string][]byte{"common.json": []byte(`{"a":"c"}`)}}); !errors.Is(err, ErrHash) {
		t.Errorf("bad file hash: %v", err)
	}
	if _, err := s.Install(v, Package{ManifestRaw: man, Files: map[string][]byte{}}); !errors.Is(err, ErrHash) {
		t.Errorf("missing file: %v", err)
	}
	extra := map[string][]byte{"common.json": files["common.json"], "evil.json": []byte(`{}`)}
	if _, err := s.Install(v, Package{ManifestRaw: man, Files: extra}); !errors.Is(err, ErrHash) {
		t.Errorf("extra file: %v", err)
	}
	if _, err := s.Install(v, Package{ManifestRaw: append(man, '#'), Files: files}); !errors.Is(err, ErrIdentity) {
		t.Errorf("swapped manifest: %v", err)
	}
	if _, err := s.Install(Verified{}, Package{ManifestRaw: man, Files: files}); !errors.Is(err, ErrIdentity) {
		t.Errorf("unverified install must fail: %v", err)
	}
	if l, _ := s.List(); len(l) != 0 {
		t.Errorf("nothing may be installed after failures: %v", l)
	}
}

func TestInstallKeepRollbackRemoveAndSwapFailure(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	s, _ := NewStore(dir, 2, DefaultLimits())
	for _, v := range []string{"1.0.0", "1.0.1", "1.0.2"} {
		if _, err := installV(t, f, s, v); err != nil {
			t.Fatalf("install %s: %v", v, err)
		}
	}
	base := filepath.Join(dir, "addons", "language", "lang-de")
	if _, err := os.Stat(filepath.Join(base, "1.0.0")); !os.IsNotExist(err) {
		t.Errorf("oldest version must be pruned with keep 2")
	}
	l, _ := s.List()
	if len(l) != 1 || l[0].Version != "1.0.2" || len(l[0].Previous) != 1 || l[0].Previous[0] != "1.0.1" {
		t.Fatalf("list: %+v", l)
	}
	if b, err := s.ReadFile(KindLanguage, "lang-de", "common.json"); err != nil || string(b) != `{"a":"b"}` {
		t.Fatalf("read: %q %v", b, err)
	}

	// A failed pointer swap leaves the old version current and removes the new directory.
	s.writePointer = func(string, pointer) error { return errors.New("disk full") }
	if _, err := installV(t, f, s, "1.0.3"); err == nil {
		t.Fatal("swap failure must fail the install")
	}
	s.writePointer = atomicWritePointer
	if l, _ := s.List(); l[0].Version != "1.0.2" {
		t.Errorf("rollback on failed swap: %+v", l)
	}
	if _, err := os.Stat(filepath.Join(base, "1.0.3")); !os.IsNotExist(err) {
		t.Errorf("failed version dir must be removed")
	}
	if ents, _ := os.ReadDir(base); func() bool {
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".stage-") || strings.Contains(e.Name(), ".tmp-") {
				return true
			}
		}
		return false
	}() {
		t.Errorf("staging leftovers")
	}

	if in, err := s.Rollback(KindLanguage, "lang-de"); err != nil || in.Version != "1.0.1" {
		t.Fatalf("rollback: %+v %v", in, err)
	}
	if err := s.Remove(KindLanguage, "lang-de"); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.List(); len(l) != 0 {
		t.Errorf("remove: %v", l)
	}
	if err := s.Remove(KindLanguage, "lang-de"); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("second remove: %v", err)
	}
}

func TestStoreRejectsTraversalAndTamperedRead(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	s, _ := NewStore(dir, 2, DefaultLimits())
	if _, err := installV(t, f, s, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"../current.json", "/etc/passwd", "common.json/../x"} {
		if _, err := s.ReadFile(KindLanguage, "lang-de", rel); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("read %q: %v", rel, err)
		}
	}
	if _, err := s.ReadFile(KindLanguage, "../x", "common.json"); err == nil {
		t.Error("traversal id must fail")
	}
	if _, err := s.ReadFile("evil", "lang-de", "common.json"); !errors.Is(err, ErrUnknownKind) {
		t.Error("unknown kind must fail")
	}
	p := filepath.Join(dir, "addons", "language", "lang-de", "1.0.0", "files", "common.json")
	if err := os.WriteFile(p, []byte(`{"a":"X"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReadFile(KindLanguage, "lang-de", "common.json"); !errors.Is(err, ErrHash) {
		t.Errorf("tampered file must not be served: %v", err)
	}
}
