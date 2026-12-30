package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmptyListsNameTheNextCommand(t *testing.T) {
	tests := []struct {
		name, want string
		print      func(*bytes.Buffer)
	}{
		{"jobs", "jobs create web", func(b *bytes.Buffer) { printJobsTable(b, "web", nil) }},
		{"scheduled tasks", "apps scheduled-tasks create web", func(b *bytes.Buffer) { printScheduledTasksTable(b, "web", nil) }},
		{"firewall rules", "firewall allow", func(b *bytes.Buffer) { printFirewallRulesTable(b, nil) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			tt.print(&out)
			if !strings.Contains(out.String(), "no "+tt.name+" yet") || !strings.Contains(out.String(), tt.want) {
				t.Fatalf("output = %q", out.String())
			}
		})
	}
}

func TestEmptyEventWebhooksNameTheNextCommand(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	args := []string{"event-webhooks", "list", "--api-url", srv.URL, "--token", "t"}
	if code := run("lr", args, &stdout, &stderr, env); code != exitOK || !strings.Contains(stdout.String(), "event-webhooks create") {
		t.Fatalf("exit = %d stdout = %s stderr = %s", code, stdout.String(), stderr.String())
	}
}
