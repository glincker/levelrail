package iac

import (
	"context"
	"strings"
	"testing"
)

const targetDoc = "version: 1\nkind: BackupTarget\nmetadata: {name: offsite}\nspec:\n  provider: r2\n  endpoint: https://r2.example.com\n  bucket: new\n"

func TestBackupTargetUpdateKeepsStoredKeys(t *testing.T) {
	f := newFake()
	f.route("GET", `/api/v1/backup-targets`, func(_ []string, _ map[string]any) (any, error) {
		return []map[string]any{{"id": "bt1", "name": "offsite", "provider": "r2", "endpoint": "https://r2.example.com", "region": "auto", "bucket": "old"}}, nil
	})
	var sent map[string]any
	f.route("PUT", `/api/v1/backup-targets/bt1`, func(_ []string, body map[string]any) (any, error) {
		sent = body
		return nil, nil
	})
	out := applyAll(t, f, targetDoc, Options{})
	if out.Applied != 1 || sent["bucket"] != "new" || sent["region"] != "auto" {
		t.Fatalf("applied %d, sent %v", out.Applied, sent)
	}
	if _, has := sent["secret_access_key"]; has {
		t.Fatalf("a key was sent without a value: %v", sent)
	}
}

func TestBackupTargetExportUsesReferences(t *testing.T) {
	f := newFake()
	f.route("GET", `/api/v1/backup-targets`, func(_ []string, _ map[string]any) (any, error) {
		return []map[string]any{{"id": "bt1", "name": "offsite", "provider": "r2", "bucket": "b"}}, nil
	})
	out, err := Export(context.Background(), f, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := out.Join(); !strings.Contains(got, "BACKUP_OFFSITE_SECRET_ACCESS_KEY") {
		t.Fatalf("export: %s", got)
	}
}
