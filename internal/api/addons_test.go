package api

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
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

const addonTestBody = `{"hello":"welt"}`

func newAddonsRouter(t *testing.T, enabled bool) (*Router, string) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
	rt.dataDir = t.TempDir()
	env := map[string]string{}
	if enabled {
		env["APP_ADDONS_ENABLED"] = "true"
	}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	return rt, seedMatrixToken(t, db, "addons-ro", []string{AbilityRead})
}

func installAddonLang(t *testing.T, rt *Router) {
	t.Helper()
	pub, _, _ := ed25519.GenerateKey(nil)
	_, pubPriv, _ := ed25519.GenerateKey(nil)
	pubKey := pubPriv.Public().(ed25519.PublicKey)
	_ = pub
	keyID := plugin.Fingerprint(pubKey)
	sum := sha256.Sum256([]byte(addonTestBody))
	man := []byte(fmt.Sprintf("api_version: 1\nid: lang-de\nkind: language\nversion: 1.0.0\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: de, dir: ltr }\nfiles:\n  - { path: common.json, sha256: \"%s\", size: %d }\n",
		hex.EncodeToString(sum[:]), len(addonTestBody)))
	msum := sha256.Sum256(man)
	e := addons.IndexEntry{
		ID: "lang-de", Kind: addons.KindLanguage, Version: "1.0.0", Publisher: "levelrail", PublisherKeyID: keyID,
		MinLevelrail: "1.5.15", ManifestSHA256: hex.EncodeToString(msum[:]), ManifestSig: addons.SignManifest(pubPriv, man),
		PackSHA256: strings.Repeat("a", 64), PackSize: 100, URLs: []string{"https://example.com/p.tgz"},
	}
	idx := addons.Index{
		Version: 1, GeneratedAt: time.Now().UTC().Format(time.RFC3339), Sequence: 1,
		PublisherKeys: []plugin.IndexKey{{KeyID: keyID, Name: "levelrail", PublicKey: base64.StdEncoding.EncodeToString(pubKey)}},
		Addons:        []addons.IndexEntry{e},
	}
	v, err := idx.Verify(e, man)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	st, on, err := rt.addonStore(r)
	if err != nil || !on {
		t.Fatalf("store: on=%v err=%v", on, err)
	}
	if _, err := st.Install(v, addons.Package{ManifestRaw: man, Files: map[string][]byte{"common.json": []byte(addonTestBody)}}); err != nil {
		t.Fatalf("install: %v", err)
	}
}

func addonGet(rt *Router, tok, path string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAddonsRoutes404WhenDisabled(t *testing.T) {
	rt, tok := newAddonsRouter(t, false)
	for _, p := range []string{"/api/v1/addons", "/api/v1/addons/lang/de/common.json"} {
		if rec := addonGet(rt, tok, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s disabled: %d", p, rec.Code)
		}
	}
}

func TestAddonsRoutesNeedAuth(t *testing.T) {
	rt, _ := newAddonsRouter(t, true)
	for _, p := range []string{"/api/v1/addons", "/api/v1/addons/lang/de/common.json"} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s anonymous: %d", p, rec.Code)
		}
	}
}

func TestAddonsListEmptyIsArray(t *testing.T) {
	rt, tok := newAddonsRouter(t, true)
	rec := addonGet(rt, tok, "/api/v1/addons", nil)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("empty list: %d %q", rec.Code, rec.Body.String())
	}
}

func TestAddonLangTraversalAndNotInstalled(t *testing.T) {
	rt, tok := newAddonsRouter(t, true)
	installAddonLang(t, rt)
	bad := []string{
		"/api/v1/addons/lang/..%2f..%2fetc/common.json",
		"/api/v1/addons/lang/de/..%2fmanifest.json",
		"/api/v1/addons/lang/de/common",
		"/api/v1/addons/lang/de/common.json.bak",
		"/api/v1/addons/lang/DE/common.json",
		"/api/v1/addons/lang/de/%2e%2e.json",
		"/api/v1/addons/lang/fr/common.json",
		"/api/v1/addons/lang/de/missing.json",
	}
	for _, p := range bad {
		if rec := addonGet(rt, tok, p, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}

func TestAddonLangHeadersAndETag(t *testing.T) {
	rt, tok := newAddonsRouter(t, true)
	installAddonLang(t, rt)
	rec := addonGet(rt, tok, "/api/v1/addons/lang/de/common.json", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != addonTestBody {
		t.Fatalf("serve: %d %q", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("content type %q", ct)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
	sum := sha256.Sum256([]byte(addonTestBody))
	want := `"` + hex.EncodeToString(sum[:]) + `"`
	if got := rec.Header().Get("ETag"); got != want {
		t.Errorf("etag %q want %q", got, want)
	}
	if rec2 := addonGet(rt, tok, "/api/v1/addons/lang/de/common.json", map[string]string{"If-None-Match": want}); rec2.Code != http.StatusNotModified {
		t.Errorf("conditional: %d", rec2.Code)
	}
	if rec3 := addonGet(rt, tok, "/api/v1/addons", nil); rec3.Code != http.StatusOK || !strings.Contains(rec3.Body.String(), "lang-de") {
		t.Errorf("list: %d %s", rec3.Code, rec3.Body.String())
	}
}
