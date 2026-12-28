package mcptools

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestNeedsConfirmOnlyForDestructiveRealRuns(t *testing.T) {
	cases := []struct {
		tool, args string
		want       bool
	}{
		{"rollback_app", `{"name":"web"}`, true},
		{"rollback_app", `{"name":"web","dry_run":true}`, false},
		{"deploy_app", `{"name":"web"}`, false},
	}
	for _, c := range cases {
		if got := needsConfirm(&mcp.CallToolParamsRaw{Name: c.tool, Arguments: json.RawMessage(c.args)}); got != c.want {
			t.Errorf("needsConfirm(%s %s) = %v, want %v", c.tool, c.args, got, c.want)
		}
	}
}

func TestConfirmMessageMasksSecrets(t *testing.T) {
	msg := confirmMessage(&mcp.CallToolParamsRaw{Name: "rollback_app", Arguments: json.RawMessage(`{"name":"web","api_key":"abcdef123456789"}`)})
	if strings.Contains(msg, "abcdef123456789") || !strings.Contains(msg, "web") {
		t.Fatalf("message = %q", msg)
	}
}
