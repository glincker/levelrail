package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

func TestAttentionResendLogsNeedsYes(t *testing.T) {
	var seen []string
	url := actionServer(t, map[string]string{
		"GET /api/v1/apps/web/log-drain/missed":  `{"app_name":"web","type":"http","host":"logs.example","lines":3,"max_lines":100,"plan_id":"p1"}`,
		"POST /api/v1/apps/web/log-drain/resend": `{"state":"running","total":3}`,
	}, &seen)
	it := attention.Item{ID: "log_drain_missed:web", Kind: attention.KindLogDrainMissed, Params: map[string]string{"app": "web"}}
	c := apiclient.NewClient(url, "t")
	var errOut strings.Builder
	sent := func() bool { return strings.Contains(strings.Join(seen, ","), "/resend") }

	if _, _, err := attentionResendLogs(t.Context(), c, "cli", &errOut, it, attentionFixFlags{}); err == nil || sent() {
		t.Fatalf("without --yes: err %v seen %v", err, seen)
	}
	if !strings.Contains(errOut.String(), "stored twice") {
		t.Fatalf("plan not shown: %q", errOut.String())
	}
	if _, _, err := attentionResendLogs(t.Context(), c, "cli", &errOut, it, attentionFixFlags{yes: true}); err != nil || !sent() {
		t.Fatalf("with --yes: err %v seen %v", err, seen)
	}
}

func TestAttentionRaiseLogBudget(t *testing.T) {
	var seen []string
	url := actionServer(t, map[string]string{
		"GET /api/v1/apps/web/log-budget": `{"max_mb":0,"default_mb":100,"effective_max_bytes":104857600}`,
		"PUT /api/v1/apps/web/log-budget": `{"max_mb":200,"default_mb":100,"effective_max_bytes":209715200}`,
	}, &seen)
	it := attention.Item{ID: "log_budget_near:web", Kind: attention.KindLogBudgetNear, Subject: "web"}
	c := apiclient.NewClient(url, "t")
	var errOut strings.Builder
	wrote := func() bool { return strings.Contains(strings.Join(seen, ","), "PUT ") }

	if _, _, err := attentionFixItem(t.Context(), c, "cli", &errOut, it, attentionFixFlags{dryRun: true}); err != nil || wrote() {
		t.Fatalf("dry run: err %v seen %v", err, seen)
	}
	if !strings.Contains(errOut.String(), "from 100 MiB to 200 MiB") {
		t.Fatalf("plan not shown: %q", errOut.String())
	}
	if _, _, err := attentionFixItem(t.Context(), c, "cli", &errOut, it, attentionFixFlags{}); err == nil || wrote() {
		t.Fatalf("without --yes: err %v seen %v", err, seen)
	}
	if _, _, err := attentionFixItem(t.Context(), c, "cli", &errOut, it, attentionFixFlags{yes: true}); err != nil || !wrote() {
		t.Fatalf("with --yes: err %v seen %v", err, seen)
	}
}
