package main

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

func TestRunLeadingWordAndRefusals(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	env := func(string) (string, bool) { return "/nonexistent/p.sock", true }
	none := func(string) (string, bool) { return "", false }
	call := func(lookup func(string) (string, bool), args ...string) error {
		return run(context.Background(), logger, args, strings.NewReader("not json"), io.Discard, lookup)
	}
	for _, args := range [][]string{{"bogus"}, {"plugin-egress", "bogus"}} {
		if err := call(env, args...); err == nil || !strings.Contains(err.Error(), `"bogus"`) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if err := call(env, "plugin-egress", "push"); err == nil {
		t.Error("a bad policy must be refused")
	}
	if err := call(none, "plugin-egress"); err == nil || !strings.Contains(err.Error(), egress.EnvPolicySocket) {
		t.Errorf("serving without a socket: %v", err)
	}
}
