package addons

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

func TestVerifyBindsEntryPublisherAndKey(t *testing.T) {
	f := newFixture(t)
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{}`)})
	idx, e := f.index(t, 1, man, "1.0.0")

	forged := e
	forged.PackSHA256 = strings.Repeat("b", 64)
	if _, err := idx.Verify(forged, man); !errors.Is(err, ErrNotListed) {
		t.Errorf("caller supplied entry: %v", err)
	}
	if _, err := idx.Verify(IndexEntry{ID: "other-pack", Version: "1.0.0"}, man); !errors.Is(err, ErrNotListed) {
		t.Errorf("unlisted entry: %v", err)
	}

	// Publisher alpha's key signs a manifest for publisher bravo's id.
	idx.PublisherKeys[0].Name = "alpha"
	idx.Addons[0].Publisher = "bravo"
	if _, err := idx.Verify(idx.Addons[0], man); !errors.Is(err, ErrUntrustedKey) {
		t.Errorf("key not bound to the id's publisher: %v", err)
	}

	// Manifest names a different publisher than the entry.
	idx, _ = f.index(t, 1, man, "1.0.0")
	idx.PublisherKeys[0].Name = "other"
	idx.Addons[0].Publisher = "other"
	if _, err := idx.Verify(idx.Addons[0], man); !errors.Is(err, ErrManifest) {
		t.Errorf("manifest publisher mismatch: %v", err)
	}
}

func TestRevokedVersionsAreRefusedEverywhere(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	s, _ := NewStore(dir, 3, DefaultLimits())
	for _, v := range []string{"1.0.0", "1.0.1"} {
		if _, err := installV(t, f, s, v); err != nil {
			t.Fatal(err)
		}
	}
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{"a":"b"}`)})
	idx, _ := f.index(t, 2, man, "1.0.0")
	idx.Revoked = []Revocation{{ID: "lang-de", Version: "1.0.0", Reason: "bad"}}

	keys := []plugin.TrustedKey{{KeyID: f.keyID, PublicKey: base64.StdEncoding.EncodeToString(f.pub)}}
	if _, err := VerifyOffline(keys, f.keyID, man, SignManifest(f.pubPriv, man), &idx); !errors.Is(err, ErrRevoked) {
		t.Errorf("offline revoked: %v", err)
	}

	s.SetIndex(idx)
	if _, err := s.Rollback(KindLanguage, "lang-de"); !errors.Is(err, ErrRevoked) {
		t.Errorf("rollback to revoked: %v", err)
	}

	idx.Revoked = []Revocation{{ID: "lang-de", Version: "1.0.1", Reason: "bad"}}
	s.SetIndex(idx)
	if _, err := s.ReadFile(KindLanguage, "lang-de", "common.json"); !errors.Is(err, ErrRevoked) {
		t.Errorf("read of revoked active version: %v", err)
	}
	sw, err := s.Sweep(idx)
	if err != nil || len(sw) != 1 || sw[0].Version != "1.0.0" || sw[0].Removed {
		t.Fatalf("sweep fallback: %+v %v", sw, err)
	}
	if b, err := s.ReadFile(KindLanguage, "lang-de", "common.json"); err != nil || len(b) == 0 {
		t.Errorf("fallback version must serve: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "addons", "language", "lang-de", "1.0.1")); !os.IsNotExist(err) {
		t.Errorf("revoked version dir must go")
	}
	idx.Revoked = []Revocation{{ID: "lang-de", Version: "1.0.0", Reason: "bad"}}
	sw, _ = s.Sweep(idx)
	if len(sw) != 1 || !sw[0].Removed {
		t.Errorf("sweep removal: %+v", sw)
	}
	if l, _ := s.List(); len(l) != 0 {
		t.Errorf("nothing may remain: %v", l)
	}
}

func TestParseIndexRollbackFreezeAndTrailingData(t *testing.T) {
	f := newFixture(t)
	man := langManifest("1.0.0", map[string][]byte{"common.json": []byte(`{}`)})
	idx, _ := f.index(t, 5, man, "1.0.0")
	raw, _ := SignIndex(f.rootPriv, idx)
	now := time.Now()
	_, sha, err := ParseIndex(raw, f.root, IndexState{Sequence: 5}, Limits{}, now)
	if err != nil {
		t.Fatalf("equal sequence, unknown hash: %v", err)
	}
	if _, _, err := ParseIndex(raw, f.root, IndexState{Sequence: 5, PayloadSHA: sha}, Limits{}, now); err != nil {
		t.Errorf("same payload at same sequence: %v", err)
	}
	if _, _, err := ParseIndex(raw, f.root, IndexState{Sequence: 6}, Limits{}, now); !errors.Is(err, plugin.ErrIndexReplay) {
		t.Errorf("lower sequence: %v", err)
	}
	if _, _, err := ParseIndex(raw, f.root, IndexState{Sequence: 5, PayloadSHA: "x"}, Limits{}, now); !errors.Is(err, plugin.ErrIndexReplay) {
		t.Errorf("same sequence, other payload: %v", err)
	}
	lim := Limits{IndexMaxAge: time.Hour}
	if _, _, err := ParseIndex(raw, f.root, IndexState{}, lim, now.Add(2*time.Hour)); !errors.Is(err, ErrIndexStale) {
		t.Errorf("frozen index: %v", err)
	}
	if _, _, err := ParseIndex(raw, f.root, IndexState{}, lim, now); err != nil {
		t.Errorf("fresh index: %v", err)
	}
	payload, _ := base64.StdEncoding.DecodeString(mustEnvelopePayload(t, raw))
	extra, _ := plugin.SignEnvelope(f.rootPriv, indexFormat, append(payload, []byte(` {"x":1}`)...))
	if _, _, err := ParseIndex(extra, f.root, IndexState{}, Limits{}, now); !errors.Is(err, plugin.ErrIndexFormat) {
		t.Errorf("trailing data: %v", err)
	}
}

func mustEnvelopePayload(t *testing.T, raw []byte) string {
	t.Helper()
	var env plugin.IndexEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	return env.Payload
}

func TestTrustRootPinned(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(nil)
	other, _, _ := ed25519.GenerateKey(nil)
	b64 := base64.StdEncoding.EncodeToString(pub)
	if _, err := TrustRoot(b64, []ed25519.PublicKey{pub}); err != nil {
		t.Errorf("pinned root: %v", err)
	}
	_, err := TrustRoot(b64, []ed25519.PublicKey{other})
	if devKeysAllowed && err != nil {
		t.Errorf("dev build accepts unknown: %v", err)
	}
	if !devKeysAllowed && !errors.Is(err, ErrUntrustedKey) {
		t.Errorf("release build must refuse unknown roots: %v", err)
	}
}

func TestReadPackEnforcesSizeAndHash(t *testing.T) {
	body := []byte("pack-bytes")
	sum := sha256.Sum256(body)
	e := IndexEntry{PackSize: int64(len(body)), PackSHA256: hex.EncodeToString(sum[:])}
	if got, err := ReadPack(bytes.NewReader(body), e); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("valid: %v", err)
	}
	if _, err := ReadPack(bytes.NewReader(append(body, 'x')), e); !errors.Is(err, ErrHash) {
		t.Errorf("oversize body: %v", err)
	}
	if _, err := ReadPack(bytes.NewReader(body[:3]), e); !errors.Is(err, ErrHash) {
		t.Errorf("short body: %v", err)
	}
	e.PackSHA256 = strings.Repeat("0", 64)
	if _, err := ReadPack(bytes.NewReader(body), e); !errors.Is(err, ErrHash) {
		t.Errorf("wrong hash: %v", err)
	}
}

func TestContentRules(t *testing.T) {
	check := func(kind, p string, data []byte) error {
		sum := sha256.Sum256(data)
		m := Manifest{Kind: kind}
		return m.VerifyFile(File{Path: p, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}, data)
	}
	png := append([]byte("\x89PNG\r\n\x1a\n"), 1, 2, 3)
	webp := append([]byte("RIFF\x00\x00\x00\x00WEBP"), 1)
	if err := check(KindBackground, "a.png", png); err != nil {
		t.Errorf("png: %v", err)
	}
	if err := check(KindBackground, "a.webp", webp); err != nil {
		t.Errorf("webp: %v", err)
	}
	for p, d := range map[string][]byte{"a.png": []byte("GIF89a"), "a.webp": []byte("RIFFxxxxWAVE"), "b.png": []byte("short")} {
		if err := check(KindBackground, p, d); !errors.Is(err, ErrContent) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if err := check(KindLanguage, "common.json", []byte(`{"a":"b"} {"c":"d"}`)); !errors.Is(err, ErrContent) {
		t.Errorf("trailing JSON: %v", err)
	}
	for _, v := range []string{`{"a":"<ScRiPt>x"}`, `{"a":{"b":["javascript:alert(1)"]}}`, `{"a":"<SVG onload=x>"}`} {
		if err := check(KindLanguage, "common.json", []byte(v)); !errors.Is(err, ErrContent) {
			t.Errorf("%s: %v", v, err)
		}
	}
	if err := check(KindDocs, "x.md", []byte("hello <svg/>")); !errors.Is(err, ErrContent) {
		t.Errorf("md html: %v", err)
	}
	if err := check(KindDocs, "x.md", []byte("# Fine\n\ntext")); err != nil {
		t.Errorf("plain md: %v", err)
	}
	for _, y := range []string{
		"services:\n  a:\n    privileged: true\n",
		"services:\n  a:\n    network_mode: host\n",
		"services:\n  a:\n    volumes:\n      - /var/run/docker.sock:/s\n",
		"services:\n  a:\n    volumes:\n      - ./data:/d\n",
		"services:\n  a:\n    volumes:\n      - type: bind\n        source: /x\n        target: /y\n",
	} {
		if err := check(KindTemplatePack, "c.yml", []byte(y)); !errors.Is(err, ErrContent) {
			t.Errorf("%q: %v", y, err)
		}
	}
	if err := check(KindTemplatePack, "c.yml", []byte("services:\n  a:\n    image: x\n    volumes:\n      - data:/d\nvolumes:\n  data: {}\n")); err != nil {
		t.Errorf("named volume: %v", err)
	}
}

func TestDurabilityPointerAndLeftovers(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	s, _ := NewStore(dir, 2, DefaultLimits())
	if _, err := installV(t, f, s, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "addons", "language", "lang-de")
	if err := os.WriteFile(filepath.Join(base, pointerFile), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := installV(t, f, s, "1.0.1"); !errors.Is(err, ErrPointer) {
		t.Errorf("install over unreadable pointer: %v", err)
	}
	_ = os.MkdirAll(filepath.Join(base, ".stage-abc", "files"), 0o700)
	_ = os.WriteFile(filepath.Join(base, "current.json.tmp-dead"), []byte("x"), 0o600)
	if _, err := NewStore(dir, 2, DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(base)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".stage-") || strings.Contains(e.Name(), ".tmp-") {
			t.Errorf("leftover %s", e.Name())
		}
	}
}

func TestErrorsHideAbsolutePaths(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	s, _ := NewStore(dir, 3, DefaultLimits())
	for _, v := range []string{"1.0.0", "1.0.1"} {
		_, _ = installV(t, f, s, v)
	}
	base := filepath.Join(dir, "addons", "language", "lang-de")
	_ = os.Remove(filepath.Join(base, "1.0.1", "files", "common.json"))
	_, err := s.ReadFile(KindLanguage, "lang-de", "common.json")
	if err == nil || strings.Contains(err.Error(), dir) || !errors.Is(err, ErrStorage) {
		t.Errorf("read error leaks or lacks sentinel: %v", err)
	}
	var se *StorageError
	if !errors.As(err, &se) || !strings.Contains(se.Detail(), dir) {
		t.Errorf("detail must keep the path for logs")
	}
	_ = os.RemoveAll(filepath.Join(base, "1.0.0"))
	if _, err := s.Rollback(KindLanguage, "lang-de"); err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("rollback error: %v", err)
	}
}

func TestRollbackComparesStoredHash(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	s, _ := NewStore(dir, 3, DefaultLimits())
	for _, v := range []string{"1.0.0", "1.0.1"} {
		_, _ = installV(t, f, s, v)
	}
	p := filepath.Join(dir, "addons", "language", "lang-de", "1.0.0", manifestFile)
	raw, _ := os.ReadFile(p)                                         //nolint:gosec // test path under TempDir
	if err := os.WriteFile(p, append(raw, '#'), 0o600); err != nil { //nolint:gosec // test path under TempDir
		t.Fatal(err)
	}
	if _, err := s.Rollback(KindLanguage, "lang-de"); !errors.Is(err, ErrHash) {
		t.Errorf("tampered previous manifest: %v", err)
	}
}
