package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

func signedFileAt(t *testing.T, w *addonWorld, version string) []byte {
	t.Helper()
	sum := sha256.Sum256([]byte(addonTestBody))
	man := []byte(fmt.Sprintf("api_version: 1\nid: lang-de\nkind: language\nversion: %s\nmin_levelrail: 1.5.15\npublisher: levelrail\nentry: { locale: de, dir: ltr }\nfiles:\n  - { path: common.json, sha256: \"%s\", size: %d }\n",
		version, hex.EncodeToString(sum[:]), len(addonTestBody)))
	data, err := addons.EncodeSignedPack(addons.Package{ManifestRaw: man, Files: map[string][]byte{"common.json": []byte(addonTestBody)}},
		plugin.Fingerprint(w.pubKey), addons.SignManifest(w.pubPriv, man))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func postFileAt(rt *Router, tok, query string, body []byte) int {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/addons/install-file"+query, strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec.Code
}

func TestAddonsInstallFileRefusesDowngradeUnlessAllowed(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, tok := w.router(t)
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/refresh", tok); c != http.StatusOK {
		t.Fatalf("refresh: %d %s", c, b)
	}
	if c := postFileAt(rt, tok, "", signedFileAt(t, w, "2.0.0")); c != http.StatusCreated {
		t.Fatalf("2.0.0: %d", c)
	}
	if c := postFileAt(rt, tok, "", signedFileAt(t, w, "1.0.0")); c != http.StatusConflict {
		t.Fatalf("older version without allow_downgrade: %d", c)
	}
	if c := postFileAt(rt, tok, "?allow_downgrade=true", signedFileAt(t, w, "1.0.0")); c != http.StatusCreated {
		t.Fatalf("older version with allow_downgrade: %d", c)
	}
}

func TestAddonsAutoUpdateAuditsRevokedSweep(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, tok := w.router(t)
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/refresh", tok); c != http.StatusOK {
		t.Fatalf("refresh: %d %s", c, b)
	}
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/install", tok); c != http.StatusCreated {
		t.Fatalf("install: %d %s", c, b)
	}
	w.publish(t, 2, true)
	w.env["APP_ADDONS_AUTO_UPDATE_DATA_PACKS"] = "true"
	if !rt.addonsAutoUpdateOnce(context.Background()) {
		t.Fatal("pass did not run")
	}
	entries, err := rt.auditLog.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var revoked, auto int
	for _, e := range entries {
		switch e.Action {
		case AuditActionAddonRevoked:
			revoked++
			if !strings.Contains(e.Detail, `"id":"lang-de"`) || !strings.Contains(e.Detail, `"removed":true`) {
				t.Fatalf("revoked detail: %s", e.Detail)
			}
		case AuditActionAddonAutoUpdate:
			auto++
		}
	}
	if revoked != 1 || auto != 1 {
		t.Fatalf("audit rows: revoked %d auto_update %d", revoked, auto)
	}
}
