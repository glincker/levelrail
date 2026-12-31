package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/vmruntime"
)

const vmPasswordPrefix = "generated password: "

// resetPassword runs the server's own recovery in the guest. The server makes the password, so
// none ever appears in an argument list, and it is shown once and only to a terminal.
func (e *vmEnv) resetPassword(ctx context.Context, user string, yes bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	// ref: 9381017a72d1
	if ciMode || !stdoutIsTerminal(stdout) {
		return errors.New("the new password is only shown on a terminal; run this there")
	}
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	name, _ := lookupEnv(vmAdminUserEnv)
	user = cmp.Or(user, strings.TrimSpace(name), "admin")
	if !yes {
		if e.input == nil {
			return errors.New("pass --yes to reset without a question")
		}
		in := e.input(stdout)
		if in == nil {
			return errors.New("pass --yes to reset without a question")
		}
		_, _ = fmt.Fprintf(stdout, "This sets a new password for %q and signs that account out. Type yes to continue: ", user)
		if line, _ := readTyped(in); strings.TrimSpace(line) != "yes" {
			return errors.New("nothing was changed")
		}
	}
	// The output holds the password, so it is never logged or put into an error.
	out, err := e.runner.Run(ctx, "shell", vmInstance, "--", "sudo", "env", "APP_DATA_DIR="+vmGuestData, vmGuestBin, "recover-admin", "--username", user)
	if err != nil {
		return fmt.Errorf("the reset of %q failed, and the password may already have changed: run this again. If there is no account yet, create it with `%s vm open`; --user names another one: %w", user, vmProg(), err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if pw, ok := strings.CutPrefix(strings.TrimSpace(line), vmPasswordPrefix); ok {
			_, _ = fmt.Fprintf(stdout, "Temporary password for %q, shown once: %s\nThe next sign in asks for a new one. Two-factor is unchanged. API tokens allowed to approve sign ins were revoked, others still work.\n", user, pw)
			return nil
		}
	}
	return errors.New("the server reported no new password, though it may have changed; run this again")
}
