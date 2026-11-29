package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAddonsInstallFilePostsPack(t *testing.T) {
	srv, rec := recordingServer(t, http.StatusCreated, apiclient.InstalledAddon{ID: "lang-de", Kind: "language", Version: "1.0.0"})
	p := filepath.Join(t.TempDir(), "lang-de.pack.json")
	if err := os.WriteFile(p, []byte(`{"manifest":"eA=="}`), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout, _ := runCLIExpectOK(t, []string{"addons", "install", "--file", p, "--api-url", srv.URL})
	if rec.method != http.MethodPost || rec.path != "/api/v1/addons/install-file" || rec.body != `{"manifest":"eA=="}` {
		t.Fatalf("call = %+v", rec)
	}
	if !strings.Contains(stdout, "lang-de") {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestAddonsInstallFileRefusesIDAndMissingFile(t *testing.T) {
	none := filepath.Join(t.TempDir(), "none.json")
	if code, _, _ := runAddonsCLI(t, "install", "--file", none, "lang-de"); code != exitUsage {
		t.Fatalf("id with --file: %d", code)
	}
	if code, _, _ := runAddonsCLI(t, "install", "--file", none); code == exitOK {
		t.Fatal("a missing file must fail")
	}
}
