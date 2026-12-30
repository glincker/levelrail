package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintDatabasesTableStateAndBackups(t *testing.T) {
	healthy := &apiclient.AppStatusSummary{Label: "Healthy"}
	var out bytes.Buffer
	printDatabasesTable(&out, []databaseResource{
		{Name: "halted", Suspended: true, Status: healthy},
		{Name: "dozing", Suspended: true, Sleeping: true},
		{Name: "broken", ProvisionState: "failed", Status: healthy},
		{Name: "nightly", BackupSchedule: "0 3 * * *", Status: healthy},
	})
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := [][]string{{"STATE", "BACKUPS"}, {"stopped", "off"}, {"sleeping", "off"}, {"failed", "off"}, {"Healthy", "0 3 * * *"}, {"broken: ", "databases provision-retry broken"}}
	if len(lines) != len(want) {
		t.Fatalf("lines = %d, want %d:\n%s", len(lines), len(want), out.String())
	}
	for i, fields := range want {
		for _, f := range fields {
			if !strings.Contains(lines[i], f) {
				t.Errorf("line %d = %q, want it to contain %q", i, lines[i], f)
			}
		}
	}
}

func TestPrintDatabaseHumanState(t *testing.T) {
	var out bytes.Buffer
	printDatabaseHuman(&out, databaseResource{Name: "halted", Suspended: true})
	for _, want := range []string{"state:    stopped", "databases start halted"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %q, want %q", out.String(), want)
		}
	}
	out.Reset()
	printDatabaseHuman(&out, databaseResource{Name: "broken", ProvisionState: "failed"})
	if n := strings.Count(out.String(), "state:"); n != 1 {
		t.Errorf("state lines = %d, want 1:\n%s", n, out.String())
	}
}
