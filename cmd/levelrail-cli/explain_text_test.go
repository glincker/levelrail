package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runExplainPiped(t *testing.T, stdin string, env map[string]string, args ...string) (string, string, int) {
	t.Helper()
	prev := stdinSource
	stdinSource = io.Reader(strings.NewReader(stdin))
	t.Cleanup(func() { stdinSource = prev })
	var out, errb bytes.Buffer
	code := runExplain("lr", args, &out, &errb, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	return out.String(), errb.String(), code
}

func TestExplainTextClassifies(t *testing.T) {
	cases := map[string]string{
		"standard_init_linux.go: exec user process caused: exec format error": "platform_mismatch",
		"write /var/lib/x: no space left on device":                           "disk_full",
		"toomanyrequests: You have reached your pull rate limit":              "registry_rate_limited",
		"unauthorized: authentication required":                               "registry_auth_failed",
		"manifest unknown: manifest unknown":                                  "image_pull_failed",
		"Error: npm ci can only install packages when in sync":                "lockfile_out_of_sync",
		"Cannot connect to the Docker daemon at unix:///x":                    "docker_unreachable",
		"Bind for 0.0.0.0:80 failed: port is already allocated":               "port_not_listening",
		"--- FAIL: connection refused":                                        "port_not_listening",
	}
	for text, want := range cases {
		out, errOut, code := runExplainPiped(t, "", nil, text)
		if code != exitOK || !strings.Contains(out, "CODE:   "+want) || !strings.Contains(out, "LINE:") {
			t.Errorf("%q: exit %d, want %s, got %q %q", text, code, want, out, errOut)
		}
	}
}

func TestExplainTextPipeAndFile(t *testing.T) {
	log := "step 1\n\x1b[31mnpm ERR! missing\x1b[0m\njava.lang.OutOfMemoryError: out of memory\ndone\n"
	path := filepath.Join(t.TempDir(), "build.log")
	if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-"}, {"--file", path}, {"--file", "-"}} {
		out, errOut, code := runExplainPiped(t, log, nil, args...)
		if code != exitOK || !strings.Contains(out, "build_out_of_memory") || !strings.Contains(out, "oom_killed") ||
			!strings.Contains(out, "if this is from a running app") || strings.Contains(out, "\x1b") {
			t.Errorf("%v: exit %d out %q err %q", args, code, out, errOut)
		}
	}
	out, _, code := runExplainPiped(t, log, nil, "--json", "-")
	if code != exitOK || !strings.Contains(out, `"matches"`) || !strings.Contains(out, `"phase"`) {
		t.Errorf("json: exit %d out %q", code, out)
	}
}

func TestExplainTextNeverEchoesSecrets(t *testing.T) {
	secrets := []string{"hunter2pass", "s3cretvalue", "abc123def456abc123def456abc123def456", "keybodyAAAAAAAAAAAAAAAA"}
	lines := []string{
		"connection refused postgres://app:hunter2pass@db:5432/x",
		"connection refused DB_PASSWORD=s3cretvalue",
		"connection refused --password s3cretvalue",
		"connection refused id abc123def456abc123def456abc123def456",
		"-----BEGIN PRIVATE KEY-----\nkeybodyAAAAAAAAAAAAAAAA\n-----END PRIVATE KEY----- connection refused",
	}
	for _, line := range lines {
		for _, args := range [][]string{{line}, {"--json", "-"}} {
			out, errOut, _ := runExplainPiped(t, line, nil, args...)
			for _, s := range secrets {
				if strings.Contains(out+errOut, s) {
					t.Errorf("%v echoed %q: %q %q", args, s, out, errOut)
				}
			}
		}
	}
	out, _, _ := runExplainPiped(t, "", nil, "odd failure DB_PASSWORD=s3cretvalue")
	if strings.Contains(out, "s3cretvalue") {
		t.Errorf("search hint echoed a secret: %q", out)
	}
}

func TestExplainTextNoMatchAndRefusals(t *testing.T) {
	out, _, code := runExplainPiped(t, "", nil, "the flux capacitor melted")
	if code != exitCheckFailed || !strings.Contains(out, `lr search "the flux capacitor melted"`) || strings.Contains(out, "CODE:") {
		t.Errorf("typed: exit %d out %q", code, out)
	}
	out, _, code = runExplainPiped(t, "weird $(rm -rf x) thing\n", nil, "-")
	if code != exitCheckFailed || !strings.Contains(out, `lr search "<the error message>"`) {
		t.Errorf("piped: exit %d out %q", code, out)
	}
	for name, stdin := range map[string]string{"empty": "", "binary": "ELF\x00\x01\x02"} {
		if out, _, code := runExplainPiped(t, stdin, nil, "-"); code != exitValidation || out != "" {
			t.Errorf("%s: exit %d out %q", name, code, out)
		}
	}
	if _, _, code := runExplainPiped(t, "", nil, "--file", filepath.Join(t.TempDir(), "nope")); code != exitValidation {
		t.Errorf("missing file: exit %d", code)
	}
}

func TestExplainTextKeepsTheEndOfLargeInput(t *testing.T) {
	log := "toomanyrequests\n" + strings.Repeat("filler line\n", 5000) + "no space left on device\n"
	out, errOut, code := runExplainPiped(t, log, map[string]string{explainMaxBytesEnv: "1000"}, "-")
	if code != exitOK || !strings.Contains(out, "disk_full") || strings.Contains(out, "rate_limited") || !strings.Contains(errOut, "only its end") {
		t.Errorf("exit %d out %q err %q", code, out, errOut)
	}
}
