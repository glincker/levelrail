package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/lastlog"
)

func TestLastLogs(t *testing.T) {
	e := &vmEnv{dataDir: t.TempDir()}
	var out bytes.Buffer
	if err := e.lastLogs(&out); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("no copy: %v", err)
	}
	if err := lastlog.Save(e.dataDir, []byte("server said bye\n"), 1024); err != nil {
		t.Fatal(err)
	}
	if err := e.lastLogs(&out); err != nil || !strings.Contains(out.String(), "server said bye") {
		t.Fatalf("%v %q", err, out.String())
	}
}
