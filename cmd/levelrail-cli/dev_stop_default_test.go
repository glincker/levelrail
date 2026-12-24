package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/localmode"
)

func devTestEnv(home string) func(string) (string, bool) {
	m := map[string]string{"HOME": home, "XDG_DATA_HOME": ""}
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

// A start with a custom dir leaves a pointer in the default dir, so a
// later stop or status without --data-dir still finds the instance.
func TestDevFollowsCustomDirFromDefault(t *testing.T) {
	home, custom := t.TempDir(), t.TempDir()
	env := devTestEnv(home)
	def, err := defaultDevDataDir("levelrail-cli", env)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := followCustomDevDir(def); ok {
		t.Fatal("no pointer yet, want none")
	}
	if err := localmode.WriteState(localmode.State{PID: os.Getpid(), DataDir: custom}); err != nil {
		t.Fatal(err)
	}
	if err := recordCustomDevDir(def, custom); err != nil {
		t.Fatal(err)
	}
	got, ok := followCustomDevDir(def)
	if !ok || got != custom {
		t.Fatalf("follow = %q, %v; want %q", got, ok, custom)
	}
	var out, errb bytes.Buffer
	if code := runDev("levelrail-cli", []string{"status", "--json"}, &out, &errb, env); code != exitOK || statusDataDir(out.Bytes()) != custom {
		t.Errorf("status code %d out %q err %q; want it to report %s", code, out.String(), errb.String(), custom)
	}
}

func TestDevStopNotRunningNamesFlag(t *testing.T) {
	var out, errb bytes.Buffer
	code := runDev("levelrail-cli", []string{"stop"}, &out, &errb, devTestEnv(t.TempDir()))
	if code != exitOK || !strings.Contains(out.String(), "--data-dir") {
		t.Errorf("code %d out %q; want not running with a --data-dir hint", code, out.String())
	}
}

func TestDevStopRequestEndsSupervisor(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, devStopFileName), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	exited := make(chan struct{})
	s := &devSupervisor{opts: devOptions{dataDir: dir}, halt: func() { cancel(); close(exited) }}
	if s.waitForExit(ctx, nil, exited) {
		t.Fatal("stop request must not restart")
	}
	if ctx.Err() == nil || takeStopRequest(dir) {
		t.Fatal("stop request not consumed")
	}
}

// JSON escapes Windows path separators, so compare the decoded value.
func statusDataDir(raw []byte) string {
	var res devStatusResult
	_ = json.Unmarshal(raw, &res)
	return res.DataDir
}
