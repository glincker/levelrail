package addons

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

const fetchBody = `{"hello":"welt"}`

type fetchEnv struct {
	f      fixture
	srv    *httptest.Server
	mu     sync.Mutex
	index  []byte
	pack   []byte
	client *Client
	store  *Store
	entry  IndexEntry
}

// newFetchEnv serves a signed index and pack from httptest. The guarded default
// client refuses loopback, so the fetchers are plain ones with the same size contract.
func newFetchEnv(t *testing.T) *fetchEnv {
	t.Helper()
	env := &fetchEnv{f: newFixture(t)}
	env.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		env.mu.Lock()
		defer env.mu.Unlock()
		if r.URL.Path == "/index" {
			_, _ = w.Write(env.index)
			return
		}
		_, _ = w.Write(env.pack)
	}))
	t.Cleanup(env.srv.Close)
	env.client = NewClient(t.TempDir())
	env.client.FetchIndex = func(_ context.Context, u string, limit int64, _ string) (plugin.IndexFetchResult, error) {
		b, err := httpGet(u, limit)
		return plugin.IndexFetchResult{Body: b}, err
	}
	env.client.FetchFile = func(_ context.Context, _ string, limit int64) ([]byte, error) {
		return httpGet(env.srv.URL+"/pack", limit)
	}
	st, err := NewStore(t.TempDir(), 2, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	env.store = st
	env.publish(t, 1, nil)
	return env
}

func httpGet(u string, limit int64) ([]byte, error) {
	resp, err := http.Get(u) //nolint:gosec // test server
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return io.ReadAll(io.LimitReader(resp.Body, limit+1))
}

// publish builds a pack and a root-signed index at seq. tweak may change the entry or index before signing.
func (e *fetchEnv) publish(t *testing.T, seq int64, tweak func(*Index, *IndexEntry)) {
	t.Helper()
	sum := sha256.Sum256([]byte(fetchBody))
	man := []byte(fmt.Sprintf("api_version: 1\nid: lang-de\nkind: language\nversion: %s\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: de, dir: ltr }\nfiles:\n  - { path: common.json, sha256: \"%s\", size: %d }\n",
		"1.0.0", hex.EncodeToString(sum[:]), len(fetchBody)))
	pack, err := EncodePack(Package{ManifestRaw: man, Files: map[string][]byte{"common.json": []byte(fetchBody)}})
	if err != nil {
		t.Fatal(err)
	}
	psum := sha256.Sum256(pack)
	msum := sha256.Sum256(man)
	ent := IndexEntry{
		ID: "lang-de", Kind: KindLanguage, Version: "1.0.0", Publisher: "levelrail", PublisherKeyID: e.f.keyID,
		MinLevelrail: "1.5.15", ManifestSHA256: hex.EncodeToString(msum[:]), ManifestSig: SignManifest(e.f.pubPriv, man),
		PackSHA256: hex.EncodeToString(psum[:]), PackSize: int64(len(pack)), URLs: []string{"https://packs.example.test/pack"},
	}
	idx := Index{
		Version: 1, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Sequence: seq,
		PublisherKeys: []plugin.IndexKey{{KeyID: e.f.keyID, Name: "levelrail", PublicKey: base64.StdEncoding.EncodeToString(e.f.pub)}},
	}
	if tweak != nil {
		tweak(&idx, &ent)
	}
	idx.Addons = []IndexEntry{ent}
	raw, err := SignIndex(e.f.rootPriv, idx)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	e.mu.Lock()
	e.index, e.pack, e.entry = raw, pack, ent
	e.mu.Unlock()
}

func (e *fetchEnv) refresh(roots ...ed25519.PublicKey) (Index, error) {
	return e.client.Refresh(context.Background(), "https://example.test/index", roots, Limits{IndexMaxAge: time.Hour})
}

// point sends the https index url to the test server.
func (e *fetchEnv) point() {
	inner := e.client.FetchIndex
	e.client.FetchIndex = func(ctx context.Context, _ string, limit int64, etag string) (plugin.IndexFetchResult, error) {
		return inner(ctx, e.srv.URL+"/index", limit, etag)
	}
}

func TestFetchRefreshInstallAndCache(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	idx, err := e.refresh(e.f.root)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	in, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "1.0.0", DefaultLimits())
	if err != nil || in.Version != "1.0.0" {
		t.Fatalf("install: %v %+v", err, in)
	}
	got, err := e.client.Cached([]ed25519.PublicKey{e.f.root}, Limits{IndexMaxAge: time.Hour})
	if err != nil || got.Sequence != 1 {
		t.Fatalf("cached: %v", err)
	}
}

func TestFetchFailsClosedWithoutRoots(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	if _, err := e.refresh(); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("no roots: %v", err)
	}
	if len(PinnedRoots()) != 0 {
		t.Fatal("no key may be embedded")
	}
}

func TestFetchRejectsBadSignatureAndKeepsLastGood(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	if _, err := e.refresh(e.f.root); err != nil {
		t.Fatal(err)
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, err := e.refresh(other); !errors.Is(err, ErrUntrustedKey) {
		t.Fatalf("wrong root: %v", err)
	}
	if _, err := e.refresh(other, e.f.root); err != nil {
		t.Fatalf("any matching root must verify: %v", err)
	}
	if _, err := e.client.Cached([]ed25519.PublicKey{e.f.root}, Limits{}); err != nil {
		t.Fatalf("last good index lost: %v", err)
	}
}

func TestFetchRejectsStaleSequenceAndAge(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	e.publish(t, 5, nil)
	if _, err := e.refresh(e.f.root); err != nil {
		t.Fatal(err)
	}
	e.publish(t, 4, nil)
	if _, err := e.refresh(e.f.root); !errors.Is(err, plugin.ErrIndexReplay) {
		t.Fatalf("rollback: %v", err)
	}
	e2 := newFetchEnv(t)
	e2.point()
	e2.publish(t, 1, func(i *Index, _ *IndexEntry) {
		i.GeneratedAt = time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	})
	if _, err := e2.refresh(e2.f.root); !errors.Is(err, ErrIndexStale) {
		t.Fatalf("stale: %v", err)
	}
}

func TestFetchRefusesHTTPIndexURL(t *testing.T) {
	e := newFetchEnv(t)
	_, err := e.client.Refresh(context.Background(), "http://example.test/index", []ed25519.PublicKey{e.f.root}, Limits{})
	if !errors.Is(err, ErrInsecureURL) {
		t.Fatalf("http url: %v", err)
	}
}

func TestInstallRejectsOversizeAndHashMismatchPacks(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	idx, err := e.refresh(e.f.root)
	if err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	good := e.pack
	e.pack = append(append([]byte{}, good...), strings.Repeat("x", 64)...)
	e.mu.Unlock()
	if _, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "1.0.0", DefaultLimits()); !errors.Is(err, ErrHash) {
		t.Fatalf("oversize: %v", err)
	}
	tampered := append([]byte{}, good...)
	tampered[len(tampered)-3] ^= 1
	e.mu.Lock()
	e.pack = tampered
	e.mu.Unlock()
	if _, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "1.0.0", DefaultLimits()); !errors.Is(err, ErrHash) {
		t.Fatalf("hash mismatch: %v", err)
	}
	if _, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "1.0.0", Limits{MaxPackBytes: 10}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("over max pack setting: %v", err)
	}
	if l, _ := e.store.List(); len(l) != 0 {
		t.Fatalf("a failed install left %d add-ons", len(l))
	}
}

func TestInstallRefusesRevokedEntry(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	e.publish(t, 1, func(i *Index, _ *IndexEntry) {
		i.Revoked = []Revocation{{ID: "lang-de", Version: "1.0.0", Reason: "bad"}}
	})
	idx, err := e.refresh(e.f.root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "1.0.0", DefaultLimits()); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked: %v", err)
	}
	if _, err := e.client.Install(context.Background(), e.store, idx, "lang-de", "9.9.9", DefaultLimits()); !errors.Is(err, ErrNotListed) {
		t.Fatalf("unlisted: %v", err)
	}
}

func TestOperatorRootsAreValidated(t *testing.T) {
	if _, err := ParseOperatorRoot("not base64!"); err == nil {
		t.Fatal("bad key accepted")
	}
	pub, _, _ := ed25519.GenerateKey(nil)
	good := base64.StdEncoding.EncodeToString(pub)
	if got := Roots(nil, []string{good, "junk"}); len(got) != 1 {
		t.Fatalf("roots: %d", len(got))
	}
}

func TestStateSurvivesRestartRefusesOlderSequence(t *testing.T) {
	e := newFetchEnv(t)
	e.point()
	e.publish(t, 5, nil)
	if _, err := e.refresh(e.f.root); err != nil {
		t.Fatal(err)
	}
	restarted := NewClient(filepath.Dir(filepath.Join(e.client.dir, "x")))
	restarted.FetchIndex, restarted.FetchFile = e.client.FetchIndex, e.client.FetchFile
	restarted.dir = e.client.dir
	e.publish(t, 4, nil)
	_, err := restarted.Refresh(context.Background(), "https://example.test/index", []ed25519.PublicKey{e.f.root}, Limits{})
	if !errors.Is(err, plugin.ErrIndexReplay) {
		t.Fatalf("older sequence after restart: %v", err)
	}
	if idx, err := restarted.Cached([]ed25519.PublicKey{e.f.root}, Limits{}); err != nil || idx.Sequence != 5 {
		t.Fatalf("persisted index: %v", err)
	}
}
