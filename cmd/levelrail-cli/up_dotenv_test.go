package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestDotEnvIsOfferedByName(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		".env.example": "API_TOKEN=\nBASE_URL=\n",
		".env":         "API_TOKEN=fake-token-value\nBASE_URL=https://fake.test\nUNRELATED=fake-extra\n",
	})
	for _, tc := range []struct {
		name, input string
		sent        bool
	}{
		{name: "accepted", input: "y\n", sent: true},
		{name: "declined by default", input: "\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prev := promptHidden
			t.Cleanup(func() { promptHidden = prev })
			promptHidden = func(io.Writer, string) (string, error) { return "", nil }
			d, stderr := newDeployEnv(), &bytes.Buffer{}
			missing := d.missing(t.Context(), nil, deployEnvTarget{dir: dir})
			if err := d.fillMissing("shop", false, missing, true, strings.NewReader(tc.input), stderr, func(string, ...any) {}); err != nil {
				t.Fatal(err)
			}
			if got := d.secrets["API_TOKEN"] == "fake-token-value" && d.plain["BASE_URL"] == "https://fake.test"; got != tc.sent {
				t.Errorf("sent = %v, want %v", got, tc.sent)
			}
			if d.has("UNRELATED") || (!tc.sent && len(d.plain)+len(d.secrets) != 0) {
				t.Error("sent a name that was not needed or not agreed to")
			}
			if out := stderr.String(); !strings.Contains(out, "API_TOKEN (secret), BASE_URL (plain)") || strings.Contains(out, "fake-") || strings.Contains(out, "fake.test") {
				t.Errorf("prompt must name keys and never values: %q", out)
			}
		})
	}
}

func TestUpNonInteractiveSendsNothingFromDotEnv(t *testing.T) {
	f, srv := newFakeUp(t)
	dir := newUpProject(t)
	writeTree(t, dir, map[string]string{".env.example": "API_TOKEN=\n", ".env": "API_TOKEN=fake-token-value\n"})

	code, out, errOut := runUpCLI(t, srv, dir, "--allow-unpushed")
	if code == exitOK || f.calls["POST /api/v1/apps"] != 0 || !strings.Contains(errOut, "--env-file "+shellQuote(filepath.Join(dir, ".env"))) {
		t.Fatalf("code=%d stderr=%q, want a stop that names the file", code, errOut)
	}
	if strings.Contains(out+errOut, "fake-token-value") {
		t.Error("output shows a value")
	}
}

func TestUpDeploysComposeFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My Shop")
	writeTree(t, dir, map[string]string{"compose.yaml": "services:\n  web:\n    image: nginx\n", ".env": "TOKEN=fake-value\n"})
	var paths, names []string
	var previews int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/compose/preview" {
			previews++
			_, _ = io.WriteString(w, `{"valid":true,"services":[]}`)
			return
		}
		paths = append(paths, r.URL.Path)
		_, names = uploadedNames(t, r)
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = io.WriteString(w, `{"done":true,"status":200,"body":{"app_id":"my-shop","revision":1,"services":[]}}`+"\n")
	}))
	defer srv.Close()
	up := func(extra ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		args := append([]string{"up", dir, "--api-url", srv.URL, "--yes"}, extra...)
		return run("lr", args, &stdout, &stderr, envMap()), stdout.String(), stderr.String()
	}

	for _, flags := range [][]string{{"--port", "80"}, {"--watch"}, {"--with", "redis"}} {
		if code, _, errOut := up(flags...); code == exitOK || !strings.Contains(errOut, flags[0]) || len(paths) != 0 || previews != 0 {
			t.Fatalf("%v: code=%d stderr=%q requests=%v, want a refusal naming the flag", flags, code, errOut, paths)
		}
	}
	if code, out, errOut := up("--dry-run"); code != exitOK || !strings.Contains(out, "compose.yaml") || len(paths) != 0 || previews != 1 {
		t.Fatalf("dry run: code=%d stdout=%q stderr=%q requests=%v", code, out, errOut, paths)
	}
	code, out, errOut := up("--no-wait")
	if code != exitOK || !slices.Equal(paths, []string{"/api/v1/apps/my-shop/compose/upload"}) || !strings.Contains(out, "revision 1") {
		t.Fatalf("code=%d requests=%v stdout=%q stderr=%q", code, paths, out, errOut)
	}
	if !slices.Equal(names, []string{"compose.yaml"}) {
		t.Errorf("uploaded %v, want only the compose file", names)
	}
}
