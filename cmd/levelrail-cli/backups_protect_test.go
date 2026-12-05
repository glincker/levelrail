package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestBackupProtectIncomplete(t *testing.T) {
	ok := apiclient.BackupProtectReport{Items: []apiclient.BackupProtectItem{{Status: "created"}, {Status: "pending_approval"}}}
	if backupProtectIncomplete(ok) {
		t.Fatal("created and held items are not a failure")
	}
	ok.Items = append(ok.Items, apiclient.BackupProtectItem{Status: "denied"})
	if !backupProtectIncomplete(ok) {
		t.Fatal("a denied item must fail the command")
	}
}
