package api

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type addonWorld struct {
	rootPub, pubKey      ed25519.PublicKey
	rootPriv, pubPriv    ed25519.PrivateKey
	dataDir, root, roTok string
	env                  map[string]string
	pack, index          []byte
}

func (w *addonWorld) router(t *testing.T) (*Router, string) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
	rt.dataDir = w.dataDir
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := w.env[k]; return v, ok })
	c := rt.addonClient()
	c.FetchIndex = func(context.Context, string, int64, string) (plugin.IndexFetchResult, error) {
		return plugin.IndexFetchResult{Body: w.index}, nil
	}
	c.FetchFile = func(_ context.Context, _ string, _ int64) ([]byte, error) { return w.pack, nil }
	return rt, seedMatrixToken(t, db, "addons-root", []string{AbilityRoot})
}

func (w *addonWorld) publish(t *testing.T, seq int64, revoke bool) {
	t.Helper()
	sum := sha256.Sum256([]byte(addonTestBody))
	man := []byte(fmt.Sprintf("api_version: 1\nid: lang-de\nkind: language\nversion: 1.0.0\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: de, dir: ltr }\nfiles:\n  - { path: common.json, sha256: \"%s\", size: %d }\n",
		hex.EncodeToString(sum[:]), len(addonTestBody)))
	pack, err := addons.EncodePack(addons.Package{ManifestRaw: man, Files: map[string][]byte{"common.json": []byte(addonTestBody)}})
	if err != nil {
		t.Fatal(err)
	}
	psum, msum := sha256.Sum256(pack), sha256.Sum256(man)
	keyID := plugin.Fingerprint(w.pubKey)
	idx := addons.Index{
		Version: 1, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Sequence: seq,
		PublisherKeys: []plugin.IndexKey{{KeyID: keyID, Name: "levelrail", PublicKey: base64.StdEncoding.EncodeToString(w.pubKey)}},
		Addons: []addons.IndexEntry{{
			ID: "lang-de", Kind: addons.KindLanguage, Version: "1.0.0", Publisher: "levelrail", PublisherKeyID: keyID,
			MinLevelrail: "1.5.15", ManifestSHA256: hex.EncodeToString(msum[:]), ManifestSig: addons.SignManifest(w.pubPriv, man),
			PackSHA256: hex.EncodeToString(psum[:]), PackSize: int64(len(pack)), URLs: []string{"https://packs.example.test/p"},
		}},
	}
	if revoke {
		idx.Revoked = []addons.Revocation{{ID: "lang-de", Version: "1.0.0", Reason: "withdrawn"}}
	}
	w.pack = pack
	if w.index, err = addons.SignIndex(w.rootPriv, idx); err != nil {
		t.Fatal(err)
	}
}

func addonCall(rt *Router, method, path, tok string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(`{"id":"lang-de","version":"1.0.0"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b)
}

func newAddonWorld(t *testing.T) *addonWorld {
	t.Helper()
	w := &addonWorld{dataDir: t.TempDir()}
	w.rootPub, w.rootPriv, _ = ed25519.GenerateKey(nil)
	w.pubKey, w.pubPriv, _ = ed25519.GenerateKey(nil)
	w.env = map[string]string{
		"APP_ADDONS_ENABLED":       "true",
		"APP_ADDONS_INDEX_URL":     "https://index.example.test/i",
		"APP_ADDONS_TRUSTED_ROOTS": `["` + base64.StdEncoding.EncodeToString(w.rootPub) + `"]`,
	}
	return w
}

func TestAddonLangFileRefusesRevokedAfterRestart(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, tok := w.router(t)
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/refresh", tok); c != http.StatusOK {
		t.Fatalf("refresh: %d %s", c, b)
	}
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/install", tok); c != http.StatusCreated {
		t.Fatalf("install: %d %s", c, b)
	}
	if c, _ := addonCall(rt, http.MethodGet, "/api/v1/addons/lang/de/common.json", tok); c != http.StatusOK {
		t.Fatalf("lang before revoke: %d", c)
	}
	// Cache a revoking index without a sweep, then restart: only the persisted index can refuse the file.
	w.publish(t, 2, true)
	if _, err := rt.addonClient().Refresh(context.Background(), w.env["APP_ADDONS_INDEX_URL"], []ed25519.PublicKey{w.rootPub}, addons.Limits{}); err != nil {
		t.Fatal(err)
	}
	rt2, tok2 := w.router(t)
	if c, _ := addonCall(rt2, http.MethodGet, "/api/v1/addons/lang/de/common.json", tok2); c != http.StatusNotFound {
		t.Fatalf("lang after restart with revoking index: %d", c)
	}
}
