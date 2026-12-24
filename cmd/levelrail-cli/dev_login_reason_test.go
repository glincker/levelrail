package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
)

// The control plane logs a refusal to stdout, so stderr alone is empty.
func TestDevLoginAndLoginLinkPrintTheControlPlaneReason(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	home := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(k, home)
	}
	old := devLoginLinkRun
	defer func() { devLoginLinkRun = old }()
	devLoginLinkRun = func(context.Context, string, []string, []string) ([]byte, []byte, error) {
		return []byte(`time=2026-01-02T03:04:05Z level=ERROR msg="login-link failed" error="no admin account yet: open the setup link first"` + "\n"), nil, errors.New("exit status 1")
	}
	dir := t.TempDir()
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	if err := localmode.WriteState(localmode.State{PID: os.Getpid(), ChildPID: os.Getpid(), DataDir: dir, Dashboard: "http://localhost:" + port, Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"login", "login-link"} {
		var out, errb bytes.Buffer
		code := runDev("levelrail-cli", []string{sub, "--data-dir", dir, "--bin", os.Args[0]}, &out, &errb, devTestEnv(home))
		if code == exitOK || !strings.Contains(errb.String(), "no admin account yet: open the setup link first") {
			t.Errorf("%s: code=%d stderr=%q", sub, code, errb.String())
		}
		if strings.Contains(errb.String(), "exit status") {
			t.Errorf("%s: stderr still shows the exit status: %q", sub, errb.String())
		}
	}
}
