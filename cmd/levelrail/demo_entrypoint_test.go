package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDemoEntrypointUsesBakedSeed(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("posix shell script")
	}
	script, err := filepath.Abs("../../deploy/demo/container-entrypoint.sh")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		age      time.Duration
		seed     string
		wantSeed bool
	}{
		{name: "fresh bake is copied", age: time.Hour, seed: "1"},
		{name: "stale bake is reseeded", age: 48 * time.Hour, seed: "1", wantSeed: true},
		{name: "other seed number is reseeded", age: time.Hour, seed: "7", wantSeed: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			baked := filepath.Join(dir, "baked")
			if err := os.MkdirAll(baked, 0o700); err != nil {
				t.Fatal(err)
			}
			files := map[string]string{
				filepath.Join(baked, ".seeded-at"):   strconv.FormatInt(time.Now().Add(-tc.age).Unix(), 10),
				filepath.Join(baked, ".seed"):        "1",
				filepath.Join(baked, "levelrail.db"): "baked",
				// The fake binary logs its calls and, on serve, what the data dir holds.
				filepath.Join(dir, "fake"): "#!/bin/sh\necho \"$2\" >>\"$LOG\"\n[ \"$2\" != serve ] || cat \"$APP_DATA_DIR/levelrail.db\" >>\"$LOG\" 2>/dev/null || true\n",
			}
			for p, body := range files {
				if err := os.WriteFile(p, []byte(body), 0o700); err != nil { //nolint:gosec // the fake binary must be executable
					t.Fatal(err)
				}
			}
			logPath := filepath.Join(dir, "log")
			cmd := exec.CommandContext(t.Context(), "/bin/sh", script) //nolint:gosec // repository script
			cmd.Env = []string{
				"PATH=" + os.Getenv("PATH"), "TMPDIR=" + dir, "LOG=" + logPath,
				"LEVELRAIL_BIN=" + filepath.Join(dir, "fake"), "APP_DEMO_SEED_DIR=" + baked, "DEMO_SEED=" + tc.seed,
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("entrypoint: %v: %s", err, out)
			}
			raw, err := os.ReadFile(logPath) //nolint:gosec // test temp file
			if err != nil {
				t.Fatal(err)
			}
			got := strings.Fields(string(raw))
			want := "serve baked"
			if tc.wantSeed {
				want = "seed serve"
			}
			if strings.Join(got, " ") != want {
				t.Fatalf("calls = %q, want %q", strings.Join(got, " "), want)
			}
		})
	}
}
