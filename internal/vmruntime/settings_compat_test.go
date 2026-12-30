package vmruntime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The fixture holds every field v2.1.0 wrote; people with that file keep their VM after an update.
func TestSettingsFromV210StillLoad(t *testing.T) {
	raw, err := os.ReadFile("testdata/settings-v2.1.0.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil { //nolint:gosec // reads a test fixture by a fixed name
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.MemoryMiB != 4096 || s.CPUs != 4 || s.DiskGiB != 40 || s.DashboardPort != 18080 || s.IngressPort != 18880 {
		t.Errorf("sizes or ports: %+v", s)
	}
	if len(s.Shares) != 1 || len(s.PrivateHosts) != 1 || s.PrivateHosts[0].Port != 5432 || s.Proxy == nil || s.CompanyCA == nil {
		t.Errorf("shares or network: %+v", s)
	}
	if s.Rebuilt || s.SetupIncomplete() {
		t.Error("an old finished VM must not look rebuilt or unfinished")
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path) //nolint:gosec // our temp file
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(saved, &after); err != nil {
		t.Fatal(err)
	}
	for key, want := range before {
		if !reflect.DeepEqual(after[key], want) {
			t.Errorf("%s changed on save: %v, want %v", key, after[key], want)
		}
	}
}

func TestSettingsWithUnknownFieldLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"memory_mib":2048,"from_a_later_version":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(path); err != nil || s.MemoryMiB != 2048 {
		t.Fatalf("got %+v, %v", s, err)
	}
}
