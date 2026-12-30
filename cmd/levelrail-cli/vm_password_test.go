package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

// recoverLima answers recover-admin the way the server prints it.
type recoverLima struct {
	*fakeLima
	out string
}

func (r recoverLima) Run(ctx context.Context, args ...string) ([]byte, error) {
	out, err := r.fakeLima.Run(ctx, args...)
	if strings.Contains(strings.Join(args, " "), "recover-admin") {
		return []byte(r.out), nil
	}
	return out, err
}

func TestVMResetPassword(t *testing.T) {
	old := stdoutIsTerminal
	t.Cleanup(func() { stdoutIsTerminal = old })
	e, f := runningVM(t)
	e.runner = recoverLima{f, "reset existing account \"admin\".\ngenerated password: s3cret-value\n"}
	env := vmEnvMap(nil)

	stdoutIsTerminal = func(io.Writer) bool { return false }
	var out bytes.Buffer
	if err := e.resetPassword(context.Background(), "", true, &out, env); err == nil || f.did("shell "+vmInstance+" -- sudo env") {
		t.Fatalf("piped output must not reset: %v", err)
	}

	stdoutIsTerminal = func(io.Writer) bool { return true }
	e.input = func(io.Writer) io.Reader { return strings.NewReader("no\n") }
	if err := e.resetPassword(context.Background(), "", false, &out, env); err == nil {
		t.Fatal("no must mean no")
	}
	if err := e.resetPassword(context.Background(), "a@b.test", true, &out, env); err != nil || strings.Count(out.String(), "s3cret-value") != 1 {
		t.Fatalf("%v %q", err, out.String())
	}
	if !strings.HasSuffix(f.calls[len(f.calls)-1], "recover-admin --username a@b.test") {
		t.Fatalf("only the user goes on the command line: %v", f.calls)
	}

	e.runner = failingLima{f, "recover-admin", errors.New("audit write failed")}
	if err := e.resetPassword(context.Background(), "", true, &out, env); err == nil || !strings.Contains(err.Error(), "may already have changed") {
		t.Fatalf("a failed reset may still have changed the password: %v", err)
	}

	f.status = "Stopped"
	if err := e.resetPassword(context.Background(), "", true, &out, env); err == nil || !strings.Contains(err.Error(), "vm start") {
		t.Fatalf("stopped VM: %v", err)
	}
}
