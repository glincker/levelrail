package api

import (
	"context"
	"strings"
	"testing"
)

func TestJoinCommandsCloudInit(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(nil, testBrand(), db, WithAgentCAFingerprint("abc123def456"))
	ctx := context.Background()

	got := rt.buildJoinCommands(ctx, "cp.example.com:9443", "tok", "abc123def456", "rack-1", false, joinDomain{})
	if !strings.HasPrefix(got.CloudInit, "#cloud-config") || !strings.Contains(got.CloudInit, "APP_NODE_NAME=rack-1") {
		t.Fatalf("cloud-config missing or wrong: %q", got.CloudInit)
	}
	if none := rt.buildJoinCommands(ctx, "cp.example.com:9443", "tok", "abc123def456", "", false, joinDomain{}); none.CloudInit != "" {
		t.Fatalf("no node name must not render a cloud-config")
	}
}
