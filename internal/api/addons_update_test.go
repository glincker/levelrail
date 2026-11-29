package api

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/plugin"
)

func postFile(rt *Router, tok string, body []byte) int {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/addons/install-file", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestAddonsInstallFile(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, tok := w.router(t)
	pkg, err := addons.DecodePack(w.pack)
	if err != nil {
		t.Fatal(err)
	}
	keyID := plugin.Fingerprint(w.pubKey)
	signed, err := addons.EncodeSignedPack(pkg, keyID, addons.SignManifest(w.pubPriv, pkg.ManifestRaw))
	if err != nil {
		t.Fatal(err)
	}
	if c := postFile(rt, tok, signed); c != http.StatusConflict {
		t.Fatalf("no verified index yet must refuse: %d", c)
	}
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/refresh", tok); c != http.StatusOK {
		t.Fatalf("refresh: %d %s", c, b)
	}
	if c := postFile(rt, tok, w.pack); c != http.StatusUnprocessableEntity {
		t.Fatalf("unsigned pack: %d", c)
	}
	_, rogue, _ := ed25519.GenerateKey(nil)
	bad, err := addons.EncodeSignedPack(pkg, keyID, addons.SignManifest(rogue, pkg.ManifestRaw))
	if err != nil {
		t.Fatal(err)
	}
	if c := postFile(rt, tok, bad); c != http.StatusUnprocessableEntity {
		t.Fatalf("wrong signature: %d", c)
	}
	w.env["APP_ADDONS_MAX_PACK_MB"] = "1"
	if c := postFile(rt, tok, []byte(strings.Repeat("a", 2<<20))); c != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize: %d", c)
	}
	delete(w.env, "APP_ADDONS_MAX_PACK_MB")
	if c := postFile(rt, tok, signed); c != http.StatusCreated {
		t.Fatalf("good pack: %d", c)
	}
	w.env["APP_ADDONS_ENABLED"] = "false"
	if c := postFile(rt, tok, signed); c != http.StatusNotFound {
		t.Fatalf("disabled: %d", c)
	}
}

func TestAddonsAutoUpdateGate(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, _ := w.router(t)
	ctx := context.Background()
	if rt.addonsAutoUpdateOnce(ctx) {
		t.Fatal("auto update must do nothing while the setting is off")
	}
	if _, err := rt.addonClient().Cached([]ed25519.PublicKey{w.rootPub}, addons.Limits{}); err == nil {
		t.Fatal("a disabled pass must not fetch the index")
	}
	w.env["APP_ADDONS_AUTO_UPDATE_DATA_PACKS"] = "true"
	if !rt.addonsAutoUpdateOnce(ctx) {
		t.Fatal("auto update must run once enabled")
	}
	if _, err := rt.addonClient().Cached([]ed25519.PublicKey{w.rootPub}, addons.Limits{}); err != nil {
		t.Fatalf("index not cached after a pass: %v", err)
	}
}
