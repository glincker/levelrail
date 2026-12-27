package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMoveProgress(t *testing.T) {
	var out bytes.Buffer
	p := newMoveProgress(&out)
	running := appVolumeMoveResource{Steps: []appVolumeMoveStepResource{{Name: "stop_app", Status: "running"}}}
	p.report(running)
	p.report(running)
	p.report(appVolumeMoveResource{Steps: []appVolumeMoveStepResource{
		{Name: "stop_app", Status: "succeeded"},
		{Name: "move_volume:data", Status: "failed", Error: "disk full"},
	}})
	want := "stop_app: running\nstop_app: succeeded\nmove_volume:data: failed (disk full)\n"
	if out.String() != want {
		t.Errorf("output = %q, want %q", out.String(), want)
	}
}

func TestPrintMoveRecovery(t *testing.T) {
	tests := []struct{ node, retry string }{
		{"node_1", "lr apps set-node web node_1 --with-volumes"},
		{"", "lr apps clear-node web --with-volumes"},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		printMoveRecovery(&out, "lr", "web", tt.node)
		for _, want := range []string{tt.retry, "lr apps start web"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("node %q: output = %q, want %q", tt.node, out.String(), want)
			}
		}
	}
}
