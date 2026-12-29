package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestEmptyBackupsAreNotedAndNeverLatest(t *testing.T) {
	history := []apiclient.BackupHistoryResource{
		{ID: "full", Status: "succeeded", StartedAt: "2026-12-01T00:00:00Z"},
		{ID: "hollow", Status: "succeeded", StartedAt: "2026-12-02T00:00:00Z", Empty: true},
	}
	if id, ok := newestSucceededBackup(history); !ok || id != "full" {
		t.Errorf("newest = %q, %v, want full", id, ok)
	}
	var out bytes.Buffer
	printEmptyBackupNotes(&out, history)
	if got := out.String(); !strings.Contains(got, "hollow is empty") || strings.Contains(got, "full") {
		t.Errorf("notes = %q", got)
	}
}
