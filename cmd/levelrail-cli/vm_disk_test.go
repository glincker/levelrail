package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/leftovers"
)

func TestVMCleanShowsOldDataButKeepsIt(t *testing.T) {
	e, f := runningVM(t)
	old := vmGuestRoot + "/replaced-20260101T000000Z"
	e.runner = scriptedLima{f, "du -sb", "2048\t1767225600\t" + old + "\n"}
	var out bytes.Buffer
	if err := e.clean(context.Background(), true, false, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Old data in the VM") || !strings.Contains(out.String(), old) {
		t.Fatalf("%q", out.String())
	}
	for _, c := range f.calls {
		if strings.Contains(c, "rm -rf") {
			t.Fatalf("--yes must not remove old data: %s", c)
		}
	}
}

func TestVMSetupImageIsOfferedOnlyAfterSetup(t *testing.T) {
	e, f := runningVM(t)
	f.status = "Stopped"
	tmpl := filepath.Join(t.TempDir(), "lima.yaml")
	if err := os.WriteFile(tmpl, []byte("images:\n- location: https://images.example/a.img\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(e.dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	e.claimImages(tmpl)
	// The one cache entry limactl would make for that address.
	dir := filepath.Join(e.limaCacheDir(), "download", "by-url-sha256", "0000")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if got := leftovers.Images(e.dataDir, e.limaCacheDir()); len(got) != 0 {
		t.Fatalf("an entry under another name was listed: %v", got)
	}
	var out bytes.Buffer
	e.printImageCache(&out)
	if out.Len() != 0 {
		t.Fatalf("nothing is cached: %q", out.String())
	}
	e.printSetupNeeds(&out)
	if !strings.Contains(out.String(), "902 MB") || !strings.Contains(out.String(), "6 GB") {
		t.Fatalf("%q", out.String())
	}
}

// scriptedLima answers one kind of guest command with fixed output.
type scriptedLima struct {
	*fakeLima
	on, out string
}

func (s scriptedLima) Run(ctx context.Context, args ...string) ([]byte, error) {
	out, err := s.fakeLima.Run(ctx, args...)
	if strings.Contains(strings.Join(args, " "), s.on) {
		return []byte(s.out), nil
	}
	return out, err
}

func TestMinFreeDiskIsOneSetting(t *testing.T) {
	for name, tc := range map[string]struct {
		env  map[string]string
		want int
	}{
		"neither": {nil, 7},
		"current": {map[string]string{envVMMinFreeGiB: "20"}, 20},
		"old":     {map[string]string{envMacMinFreeGiB: "30"}, 30},
		"both":    {map[string]string{envVMMinFreeGiB: "20", envMacMinFreeGiB: "30"}, 20},
	} {
		if got := minFreeGiB(vmEnvMap(tc.env), 7); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestVMImageClaimEnds(t *testing.T) {
	e, _ := runningVM(t)
	tmpl := filepath.Join(t.TempDir(), "lima.yaml")
	if err := os.WriteFile(tmpl, []byte("images:\n- location: https://images.example/a.img\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.claimImages(tmpl)
	record := leftovers.ImageRecordPath(e.dataDir)
	if slices.Contains(e.deletionPlan(false, false).paths, record) || !slices.Contains(e.deletionPlan(true, false).paths, record) {
		t.Fatal("only uninstall removes the record")
	}
	var out bytes.Buffer
	if err := e.clean(context.Background(), false, false, &out); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(record); err != nil || strings.Contains(string(raw), "images.example") { //nolint:gosec // our temp file
		t.Fatalf("a claim with no download must end: %q %v", raw, err)
	}
}
