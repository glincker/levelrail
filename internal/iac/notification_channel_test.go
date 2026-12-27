package iac

import (
	"context"
	"strings"
	"testing"
)

const channelDoc = "version: 1\nkind: NotificationChannel\nmetadata: {name: ops}\nspec:\n  type: slack\n  url: {secretRef: OPS_URL}\n"

func TestNotificationChannelRejectsLiteralURL(t *testing.T) {
	docs, issues := ParseDocuments([]Source{{Name: "c.yaml", Data: []byte("version: 1\nkind: NotificationChannel\nmetadata: {name: ops}\nspec: {type: slack, url: \"https://hooks.example.com/x\"}\n")}})
	if len(issues) == 0 {
		_, issues = Build(docs, Options{})
	}
	if len(issues) == 0 {
		t.Fatal("a literal URL was accepted")
	}
}

func TestNotificationChannelUpdateKeepsStoredURL(t *testing.T) {
	f := newFake()
	f.channels = []map[string]any{{"id": "ch1", "name": "ops", "kind": "slack", "enabled": false, "notify_url": "masked"}}
	var sent map[string]any
	f.route("PUT", `/api/v1/notification-channels/ch1`, func(_ []string, body map[string]any) (any, error) {
		sent = body
		return nil, nil
	})
	out := applyAll(t, f, channelDoc, Options{})
	if out.Applied != 1 || sent["notify_url"] != "masked" || sent["enabled"] != true {
		t.Fatalf("applied %d, sent %v", out.Applied, sent)
	}
}

func TestNotificationChannelExportHasNoSecret(t *testing.T) {
	f := newFake()
	f.channels = []map[string]any{{"id": "ch1", "name": "ops", "kind": "slack", "enabled": true, "notify_url": "https://hooks.example.com/TOPSECRET"}}
	out, err := Export(context.Background(), f, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := out.Join()
	if strings.Contains(got, "TOPSECRET") || !strings.Contains(got, "CHANNEL_OPS_URL") {
		t.Fatalf("export: %s", got)
	}
}
