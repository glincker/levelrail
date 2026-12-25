package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_BucketWebhookResendAsksFirst(t *testing.T) {
	var calls []exportCall
	srv := newExportServer(t, &calls, func(*http.Request) (int, any) { return 202, apiclient.WebhookResend{Queued: 3} })
	args := []string{"storage", "buckets", "webhooks", "resend", "bkt_1", "hook_1", "--api-url", srv.URL}
	runCLIExpectValidationError(t, args)
	if len(calls) != 0 {
		t.Fatalf("sent without --yes: %+v", calls)
	}
	stdout, _ := runCLIExpectOK(t, append(args, "--yes"))
	if len(calls) != 1 || calls[0].path != "/api/v1/storage/buckets/bkt_1/webhooks/hook_1/resend-failed" || !strings.Contains(stdout, "3 failed deliveries queued") {
		t.Fatalf("calls = %+v stdout = %q", calls, stdout)
	}
}

func TestRun_LogResendStop(t *testing.T) {
	var calls []exportCall
	srv := newExportServer(t, &calls, func(*http.Request) (int, any) {
		return 200, apiclient.LogResendStatus{State: "stopped", Sent: 5, Total: 9}
	})
	stdout, _ := runCLIExpectOK(t, []string{"apps", "log-drain", "resend", "web", "--stop", "--api-url", srv.URL})
	if len(calls) != 1 || calls[0].method != http.MethodDelete || calls[0].path != "/api/v1/apps/web/log-drain/resend" || !strings.Contains(stdout, "5 of 9") {
		t.Fatalf("calls = %+v stdout = %q", calls, stdout)
	}
	runCLIExpectValidationError(t, []string{"apps", "log-drain", "resend", "web", "--stop", "--yes", "--api-url", srv.URL})
}

func TestRun_AlertSilenceDryRunSavesNothing(t *testing.T) {
	var calls []exportCall
	srv := newExportServer(t, &calls, func(*http.Request) (int, any) {
		return 200, apiclient.AlertSilencePreview{Rules: 2, Allowed: true}
	})
	stdout, _ := runCLIExpectOK(t, []string{"alerts", "silences", "create", "--dry-run", "--app", "web", "--label", "env=prod", "--api-url", srv.URL})
	if len(calls) != 1 || calls[0].method != http.MethodGet || calls[0].path != "/api/v1/alert-silences/preview?app=web" {
		t.Fatalf("calls = %+v", calls)
	}
	if !strings.Contains(stdout, "covers 2 alert rules") || !strings.Contains(stdout, "ignores --label") {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestRun_EventWebhooksListShowsDroppedEvents(t *testing.T) {
	status := 200
	var calls []exportCall
	srv := newExportServer(t, &calls, func(r *http.Request) (int, any) {
		if r.URL.Path == "/api/v1/event-webhook-intake" {
			return status, apiclient.EventWebhookIntake{Dropped: 4}
		}
		return 200, []apiclient.EventWebhookResource{{ID: "whk_1", Name: "siem"}}
	})
	args := []string{"event-webhooks", "list", "--api-url", srv.URL}
	if stdout, _ := runCLIExpectOK(t, args); !strings.Contains(stdout, "4 events were dropped") {
		t.Fatalf("stdout = %q", stdout)
	}
	status = 403
	if stdout, stderr := runCLIExpectOK(t, args); strings.Contains(stdout, "dropped") || stderr != "" {
		t.Fatalf("stdout = %q stderr = %q", stdout, stderr)
	}
}
