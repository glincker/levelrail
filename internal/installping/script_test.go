package installping

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Runs the install.sh ping block with a fake curl that records its body.
func TestInstallScriptPing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	raw, err := os.ReadFile("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(raw), "# installping:begin\n")
	block, _, ok2 := strings.Cut(rest, "# installping:end")
	if !ok || !ok2 {
		t.Fatal("install.sh has no installping markers")
	}
	const url = "LEVELRAIL_TELEMETRY_URL=https://ping.example.test"
	for name, tc := range map[string]struct {
		env  []string
		send bool
	}{
		"sends":        {[]string{url}, true},
		"empty url":    {nil, false},
		"do not track": {[]string{url, "DO_NOT_TRACK=1"}, false},
		"env off":      {[]string{url, "LEVELRAIL_TELEMETRY=off"}, false},
		"ci":           {[]string{url, "CI=true"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			out := filepath.Join(dir, "body")
			fake := "#!/bin/sh\nwhile [ $# -gt 0 ]; do [ \"$1\" != --data ] || printf '%s' \"$2\" >\"" + out + ".tmp\"; shift; done\nmv \"" + out + ".tmp\" \"" + out + "\"\n"
			if err := os.WriteFile(filepath.Join(dir, "curl"), []byte(fake), 0o700); err != nil { //nolint:gosec // test stub
				t.Fatal(err)
			}
			script := "set -eu\nDATA_DIR='" + dir + "'\nOFFLINE=0\nGOARCH=amd64\nsetting() { :; }\n" + block + "\ntelemetry_send install v1.2.3\n"
			cmd := exec.Command("sh", "-c", script) //nolint:gosec // test script
			cmd.Env = append([]string{"PATH=" + dir + ":" + os.Getenv("PATH")}, tc.env...)
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("script: %v: %s", err, b)
			}
			if !tc.send {
				if _, err := os.Stat(filepath.Join(dir, IDFile)); err == nil {
					t.Fatal("blocked ping still created an instance id")
				}
				return
			}
			var body []byte
			for range 100 {
				if body, err = os.ReadFile(out); err == nil { //nolint:gosec // path is inside this test's temp dir
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
			var p Payload
			if err := json.Unmarshal(body, &p); err != nil {
				t.Fatalf("body %q: %v", body, err)
			}
			id, err := InstanceID(dir)
			want := Payload{InstanceID: id, Event: EventInstall, Version: "v1.2.3", OS: "linux", Arch: "amd64", InstallMethod: "script"}
			if err != nil || p != want {
				t.Fatalf("payload = %+v, want %+v (%v)", p, want, err)
			}
		})
	}
}
