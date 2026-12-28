package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/fsacl"
	"github.com/glincker/levelrail/internal/localmode"
)

const (
	// devDBFileName matches the control plane's database name in its data directory.
	devDBFileName      = "levelrail.db"
	devDefaultAdmin    = "admin"
	devPasswordPrefix  = "generated password: "
	devAccountPrefix   = "local-account-"
	devAdminTmpPattern = ".local-admin-*"
)

// devResetAdvice restates recover-admin advice in this command's flags.
var devResetAdvice = strings.NewReplacer("--username", "--user", ", or add --create to create a new root account", "")

type devResetPasswordResult struct {
	Username  string `json:"username"`
	AdminFile string `json:"admin_file"`
}

// devResetPassword resets the local admin through the control plane's recover-admin
// command, which generates the password so it never appears in any argument list.
func devResetPassword(prog string, o devOptions, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	res, err := resetDevAdmin(prog, o, lookupEnv)
	if err == nil && o.jsonOut {
		err = writeJSONValue(stdout, res)
	} else if err == nil {
		_, err = fmt.Fprintf(stdout, "password reset for %q\ntemporary password saved in %s\nthe next dashboard sign-in asks for a new one; the file is not updated then\n", res.Username, res.AdminFile)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev reset-password: %v\n", prog, err)
		return exitValidation
	}
	return exitOK
}

func resetDevAdmin(prog string, o devOptions, lookupEnv func(string) (string, bool)) (res devResetPasswordResult, err error) {
	st, ok, err := localmode.ReadState(o.dataDir)
	if err != nil {
		return res, err
	}
	if !ok || !supervisorAlive(st) {
		st = localmode.State{DataDir: o.dataDir}
	}
	if _, err := os.Stat(filepath.Join(o.dataDir, devDBFileName)); err != nil && st.Container == "" {
		return res, fmt.Errorf("no local instance in %s, or it runs in Docker and is stopped; start it with: %s dev", o.dataDir, prog)
	}
	saved, _, err := localmode.LoadAdmin(o.dataDir)
	if err != nil {
		return res, err
	}
	admin := cmp.Or(saved.Username, devDefaultAdmin)
	user, target := cmp.Or(o.user, admin), localmode.AdminFilePath(o.dataDir)
	// The saved password may exist nowhere else, so another account gets its own file.
	if user != admin {
		target = filepath.Join(o.dataDir, devAccountPrefix+url.QueryEscape(user)+".json")
	}
	// The file is created and locked down first, so a reset is not left without a place to save it.
	tmp, err := os.CreateTemp(o.dataDir, devAdminTmpPattern)
	if err != nil {
		return res, fmt.Errorf("prepare the admin file: %w", err)
	}
	defer func() { _, _ = tmp.Close(), os.Remove(tmp.Name()) }()
	if err := fsacl.ProtectLocal(tmp.Name()); err != nil {
		return res, err
	}
	out, errOut, err := runInstanceCommand(context.Background(), prog, o, st, lookupEnv, []string{"recover-admin", "--username", user})
	if err != nil {
		return res, errors.New(devResetAdvice.Replace(controlPlaneError(out, errOut, err).Error()))
	}
	password := ""
	for _, line := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), devPasswordPrefix); ok {
			password = p
		}
	}
	if password == "" {
		return res, errors.New("the control plane did not report a new password, though it may have changed; is it the same version as this CLI?")
	}
	res = devResetPasswordResult{Username: user, AdminFile: target}
	if err := saveDevAdmin(tmp, res.AdminFile, localmode.Admin{Username: user, Password: password}); err != nil {
		return res, fmt.Errorf("the password was changed but not saved, run this again: %w", err)
	}
	return res, nil
}

func saveDevAdmin(tmp *os.File, path string, a localmode.Admin) error {
	raw, err := json.Marshal(a) //nolint:gosec // this is the owner-only file that stores the password
	if err != nil {
		return fmt.Errorf("encode admin file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		return fmt.Errorf("write admin file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write admin file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replace admin file: %w", err)
	}
	return nil
}
