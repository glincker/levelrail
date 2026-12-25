package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/sourceupload"
)

const envExampleBody = "STRIPE_SECRET_KEY=\nBASE_URL=\nLOG_LEVEL=info\nPORT=\n"

func TestUpStopsOnMissingVariables(t *testing.T) {
	f, srv := newFakeUp(t)
	dir := newUpProject(t)
	writeTree(t, dir, map[string]string{".env.example": envExampleBody})

	code, _, errOut := runUpCLI(t, srv, dir, "--allow-unpushed", "--env", "BASE_URL=https://x.test")
	if code == exitOK || !strings.Contains(errOut, "--secret STRIPE_SECRET_KEY=VALUE") {
		t.Fatalf("code=%d stderr=%q, want a failure naming the missing secret", code, errOut)
	}
	if strings.Contains(errOut, "LOG_LEVEL") || strings.Contains(errOut, "PORT=VALUE") || f.calls["POST /api/v1/apps"] != 0 {
		t.Fatalf("listed a variable that is not missing, or created the app: %q", errOut)
	}

	writeTree(t, dir, map[string]string{"prod.env": "STRIPE_SECRET_KEY=sk-hunter2\nBASE_URL=https://file.test\nMODE=blue-value\n"})
	code, out, errOut := runUpCLI(t, srv, dir, "--allow-unpushed", "--env", "BASE_URL=https://x.test", "--env-file", filepath.Join(dir, "prod.env"))
	if code != exitOK {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if f.app.Secrets["STRIPE_SECRET_KEY"] != "sk-hunter2" || f.app.Env["BASE_URL"] != "https://x.test" || f.app.Env["MODE"] != "blue-value" {
		t.Error("variables were not split into secrets and env, or the file beat a flag")
	}
	for _, v := range []string{"hunter2", "blue-value", "x.test", "file.test"} {
		if strings.Contains(out+errOut, v) {
			t.Errorf("output shows a variable's value (%s)", v)
		}
	}

	writeTree(t, dir, map[string]string{".env.example": envExampleBody + "ADDED_LATER=\n"})
	code, _, errOut = runUpCLI(t, srv, dir, "--allow-unpushed", "--json")
	if code != exitOK || !strings.Contains(errOut, "warning:") || !strings.Contains(errOut, "ADDED_LATER") {
		t.Fatalf("existing app: code=%d stderr=%q, want only a warning", code, errOut)
	}
}

func TestExistingAppStillNeedsSpecSecrets(t *testing.T) {
	missing := []neededEnv{{Key: "API_KEY", Secret: true, Source: appSpecSource}, {Key: "BASE_URL", Source: ".env.example"}}
	stderr := &bytes.Buffer{}
	err := newDeployEnv().fillMissing("shop", true, missing, false, strings.NewReader(""), stderr, func(string, ...any) {})
	if err == nil || !strings.Contains(err.Error(), "API_KEY") || strings.Contains(err.Error(), "BASE_URL") || !strings.Contains(stderr.String(), "BASE_URL") {
		t.Fatalf("err=%v stderr=%q", err, stderr)
	}
}

func TestEnvFileIsNotUploaded(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"prod.env": "TOKEN=hunter2\n", "main.go": "package main\n"})
	d := newDeployEnv()
	d.file = filepath.Join(dir, "prod.env")
	for _, include := range [][]string{nil, {"prod.env"}} {
		plan, err := sourceupload.Scan(t.Context(), dir, sourceupload.Options{Include: include})
		if err != nil {
			t.Fatal(err)
		}
		d.dropEnvFile(&plan, include)
		if want := 1 + len(include); len(plan.Files) != want {
			t.Errorf("include %v: %d files, want %d", include, len(plan.Files), want)
		}
	}
}

func TestDeployEnvPrompts(t *testing.T) {
	prev := promptHidden
	t.Cleanup(func() { promptHidden = prev })
	var hidden []string
	promptHidden = func(_ io.Writer, label string) (string, error) {
		hidden = append(hidden, label)
		return "sk-hunter2", nil
	}
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{".env.example": envExampleBody + "OPTIONAL_NAME=\n"})
	d, stderr := newDeployEnv(), &bytes.Buffer{}
	missing := d.missing(t.Context(), nil, deployEnvTarget{dir: dir})
	if err := d.fillMissing("shop", false, missing, true, strings.NewReader("https://x.test\n\n"), stderr, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	if len(hidden) != 1 || d.secrets["STRIPE_SECRET_KEY"] != "sk-hunter2" || d.plain["BASE_URL"] != "https://x.test" || d.has("OPTIONAL_NAME") {
		t.Errorf("hidden prompts = %v, plain names = %d, secret names = %d", hidden, len(d.plain), len(d.secrets))
	}
	if strings.Contains(stderr.String(), "hunter2") {
		t.Error("the prompt echoed a secret")
	}
}

func TestDeployEnvBadFlagHidesText(t *testing.T) {
	code, out, errOut := runDeployCLI([]string{"deploy", t.TempDir(), "--secret", "hunter2", "--api-url", "http://127.0.0.1:1"}, nil)
	if code == exitOK || strings.Contains(out+errOut, "hunter2") || !strings.Contains(errOut, "--secret needs KEY=VALUE") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}
