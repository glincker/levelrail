package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintDatabaseHumanProvision(t *testing.T) {
	healthy := databaseResource{Name: "orders", Engine: "postgres", Version: "16"}
	var base bytes.Buffer
	printDatabaseHuman(&base, healthy)

	tests := []struct {
		name, state, reason string
		want, absent        []string
	}{
		{"ready adds nothing", "ready", "", nil, []string{"state:", "reason:", "provision-"}},
		{"pending says why only", "pending", "waiting for the node", []string{"state:    pending", "reason:   waiting for the node"}, []string{"provision-"}},
		{"failed offers both commands", "failed", "image pull failed", []string{"state:    failed", "reason:   image pull failed", "databases provision-retry orders", "databases provision-discard orders"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := healthy
			d.ProvisionState, d.ProvisionReason = tt.state, tt.reason
			var out bytes.Buffer
			printDatabaseHuman(&out, d)
			if len(tt.want) == 0 && out.String() != base.String() {
				t.Errorf("output changed: %q, want %q", out.String(), base.String())
			}
			for _, w := range tt.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output %q missing %q", out.String(), w)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(out.String(), a) {
					t.Errorf("output %q should not contain %q", out.String(), a)
				}
			}
		})
	}
}
