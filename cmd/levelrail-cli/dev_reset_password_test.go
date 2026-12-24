package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/localmode"
)

func stubControlPlane(t *testing.T, fn func(env, args []string) ([]byte, []byte, error)) {
	t.Helper()
	old := devLoginLinkRun
	t.Cleanup(func() { devLoginLinkRun = old })
	devLoginLinkRun = func(_ context.Context, _ string, env, args []string) ([]byte, []byte, error) { return fn(env, args) }
}

func devInstanceDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, devDBFileName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runResetPassword(t *testing.T, dir string, extra ...string) (code int, output string) {
	t.Helper()
	var out, errb bytes.Buffer
	args := append([]string{"reset-password", "--data-dir", dir, "--bin", os.Args[0]}, extra...)
	code = runDev("levelrail-cli", args, &out, &errb, devTestEnv(t.TempDir()))
	return code, out.String() + errb.String()
}

func TestDevResetPasswordRewritesTheAdminFile(t *testing.T) {
	const secret = "generated-secret-value"
	for _, tc := range []struct {
		name, existing, want string
		flags                []string
	}{
		{name: "keeps the saved account", existing: `{"username":"owner@example.com","password":"old"}`, want: "owner@example.com"},
		{name: "defaults to admin", want: "admin"},
		{name: "user flag names the saved account", existing: `{"username":"me@example.com","password":"old"}`, flags: []string{"--user", "me@example.com"}, want: "me@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := devInstanceDir(t)
			if tc.existing != "" {
				if err := os.WriteFile(localmode.AdminFilePath(dir), []byte(tc.existing), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			stubControlPlane(t, func(env, args []string) ([]byte, []byte, error) {
				if got := strings.Join(args, " "); got != "recover-admin --username "+tc.want {
					t.Errorf("args = %q", got)
				}
				if env[len(env)-1] != "APP_DATA_DIR="+dir {
					t.Error("data dir not passed to the control plane")
				}
				return []byte("reset existing account.\ngenerated password: " + secret + "\n"), nil, nil
			})
			code, output := runResetPassword(t, dir, tc.flags...)
			if code != exitOK {
				t.Fatalf("code=%d output=%q", code, output)
			}
			if strings.Contains(output, secret) {
				t.Error("password printed")
			}
			admin, ok, err := localmode.LoadAdmin(dir)
			if err != nil || !ok || admin.Username != tc.want || admin.Password != secret {
				t.Errorf("admin file: ok=%v err=%v username=%q", ok, err, admin.Username)
			}
		})
	}
}

func TestDevResetPasswordLeavesTheFileAloneOnRefusal(t *testing.T) {
	dir := devInstanceDir(t)
	const before = `{"username":"admin","password":"old"}`
	if err := os.WriteFile(localmode.AdminFilePath(dir), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	stubControlPlane(t, func([]string, []string) ([]byte, []byte, error) {
		return []byte(`level=ERROR msg="recover-admin failed" error="no account named \"admin\". Use one of these with --username, or add --create to create a new root account"`), nil, errors.New("exit status 1")
	})
	code, output := runResetPassword(t, dir)
	if code == exitOK || !strings.Contains(output, "no account named \"admin\". Use one of these with --user\n") {
		t.Errorf("code=%d output=%q", code, output)
	}
	got, err := os.ReadFile(localmode.AdminFilePath(dir))
	if err != nil || string(got) != before {
		t.Errorf("admin file changed: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".local-admin-*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestDevResetPasswordRefusesADirWithoutAnInstance(t *testing.T) {
	stubControlPlane(t, func([]string, []string) ([]byte, []byte, error) {
		t.Error("control plane run against a folder with no database")
		return nil, nil, nil
	})
	if code, output := runResetPassword(t, t.TempDir()); code == exitOK || !strings.Contains(output, "no local instance") {
		t.Errorf("code=%d output=%q", code, output)
	}
}

// local-admin.json can hold the only copy of the admin password.
func TestDevResetPasswordOfAnotherAccountKeepsTheSavedAdmin(t *testing.T) {
	dir := devInstanceDir(t)
	const before = `{"username":"admin","password":"old"}`
	if err := os.WriteFile(localmode.AdminFilePath(dir), []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	stubControlPlane(t, func([]string, []string) ([]byte, []byte, error) {
		return []byte("generated password: new-value\n"), nil, nil
	})
	code, output := runResetPassword(t, dir, "--user", "me@example.com")
	file := filepath.Join(dir, "local-account-me%40example.com.json")
	if code != exitOK || !strings.Contains(output, file) {
		t.Fatalf("code=%d output=%q", code, output)
	}
	if got, err := os.ReadFile(file); err != nil || !strings.Contains(string(got), "new-value") { //nolint:gosec // test temp file
		t.Errorf("account file: %v", err)
	}
	if got, err := os.ReadFile(localmode.AdminFilePath(dir)); err != nil || string(got) != before {
		t.Errorf("saved admin replaced: %v", err)
	}
}
