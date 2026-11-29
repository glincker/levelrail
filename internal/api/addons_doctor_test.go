package api

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/addons"
)

func addonDoctorRows(t *testing.T, rt *Router) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, r := range rt.doctorCheckAddons(context.Background()) {
		got[r.Code] = r.Status
	}
	return got
}

func TestDoctorAddonsOffReportsNothing(t *testing.T) {
	w := newAddonWorld(t)
	w.env["APP_ADDONS_ENABLED"] = "false"
	rt, _ := w.router(t)
	if rows := rt.doctorCheckAddons(context.Background()); len(rows) != 0 {
		t.Fatalf("rows while disabled: %+v", rows)
	}
}

func TestDoctorAddonsTamperedPackFails(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, tok := w.router(t)
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/refresh", tok); c != http.StatusOK {
		t.Fatalf("refresh: %d %s", c, b)
	}
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/install", tok); c != http.StatusCreated {
		t.Fatalf("install: %d %s", c, b)
	}
	rows := addonDoctorRows(t, rt)
	if rows[doctorAddonsIndex] != doctorStatusOK || rows[doctorAddonsPackHash] != doctorStatusOK || rows[doctorAddonsRoot] != doctorStatusOK {
		t.Fatalf("healthy rows: %v", rows)
	}
	f := filepath.Join(w.dataDir, "addons", addons.KindLanguage, "lang-de", "1.0.0", "files", "common.json")
	if err := os.WriteFile(f, []byte(`{"a":"tampered"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if rows := addonDoctorRows(t, rt); rows[doctorAddonsPackHash] != doctorStatusFail {
		t.Fatalf("tampered rows: %v", rows)
	}
}

func TestDoctorAddonsRevokedInstallWarns(t *testing.T) {
	w := newAddonWorld(t)
	w.publish(t, 1, false)
	rt, tok := w.router(t)
	addonCall(rt, http.MethodPost, "/api/v1/addons/refresh", tok)
	if c, b := addonCall(rt, http.MethodPost, "/api/v1/addons/install", tok); c != http.StatusCreated {
		t.Fatalf("install: %d %s", c, b)
	}
	w.publish(t, 2, true)
	// Cache the revoking index without a sweep so the install stays on disk.
	if _, err := rt.addonClient().Refresh(context.Background(), w.env["APP_ADDONS_INDEX_URL"], []ed25519.PublicKey{w.rootPub}, addons.Limits{}); err != nil {
		t.Fatal(err)
	}
	if rows := addonDoctorRows(t, rt); rows[doctorAddonsRevoked] != doctorStatusWarn {
		t.Fatalf("revoked rows: %v", rows)
	}
}

func TestDoctorAddonsNoRootWarns(t *testing.T) {
	w := newAddonWorld(t)
	delete(w.env, "APP_ADDONS_TRUSTED_ROOTS")
	rt, _ := w.router(t)
	rows := addonDoctorRows(t, rt)
	if rows[doctorAddonsRoot] != doctorStatusWarn || rows[doctorAddonsIndex] != doctorStatusWarn {
		t.Fatalf("no root rows: %v", rows)
	}
}
