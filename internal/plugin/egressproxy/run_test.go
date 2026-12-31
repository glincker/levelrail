package egressproxy

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

func TestPluginEgressSidecarRunsAndStops(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := Serve(context.Background(), logger, func(string) (string, bool) { return "", false }); err == nil {
		t.Fatal("missing socket env must fail")
	}

	dir, err := os.MkdirTemp("/tmp", "egr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "p.sock")
	env := map[string]string{
		egress.EnvPolicySocket: sock,
		egress.EnvPolicyCache:  filepath.Join(dir, "cache.json"),
		egress.EnvListen:       "127.0.0.1:0",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, logger, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	}()

	p := egress.Policy{Version: 1, Plugins: []egress.PluginPolicy{{Name: "a", SecretHash: egress.HexHash(egress.HashSecret("s"))}}}
	var pushErr error
	for i := 0; i < 100; i++ {
		if pushErr = egress.PushPolicy(ctx, sock, p); pushErr == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if pushErr != nil {
		t.Fatal(pushErr)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("sidecar did not stop")
	}
}

func TestPluginEgressControlVerbs(t *testing.T) {
	ctx := context.Background()
	none := func(string) (string, bool) { return "", false }
	if err := Control(ctx, "push", strings.NewReader("{}"), io.Discard, none); err == nil {
		t.Fatal("a missing socket env must fail")
	}
	sockEnv := func(string) (string, bool) { return "/nonexistent/p.sock", true }
	if err := Control(ctx, "bogus", strings.NewReader(""), io.Discard, sockEnv); err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown verb: %v", err)
	}
	if err := Control(ctx, "push", strings.NewReader("not json"), io.Discard, sockEnv); err == nil {
		t.Fatal("a bad policy must be refused before any socket use")
	}
}

func TestMainRefusesBadInput(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	none := func(string) (string, bool) { return "", false }
	for name, args := range map[string][]string{"serve without socket": nil, "verb without socket": {"push"}} {
		if err := Main(context.Background(), logger, args, strings.NewReader("{}"), io.Discard, none); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
	sockEnv := func(string) (string, bool) { return "/nonexistent/p.sock", true }
	if err := Main(context.Background(), logger, []string{"bogus"}, strings.NewReader(""), io.Discard, sockEnv); err == nil {
		t.Error("unknown verb accepted")
	}
}
