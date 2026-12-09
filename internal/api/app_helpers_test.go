package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestHelperFailureAndDeclared(t *testing.T) {
	conds := []reconcile.Condition{{
		Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionFalse, Reason: conditionReasonInitFailed,
		Message: `application/web: init container "migrate": exited 3, last output: boom` + "\nline two",
	}}
	f := helperFailureFrom(conds)
	if !f.matches(helperKindInit, "migrate") {
		t.Fatalf("failure = %+v", f)
	}
	if code := f.exitCode(); code == nil || *code != 3 {
		t.Fatalf("exit code = %v", code)
	}
	if got := failureLogEntries(conds, helperKindInit, "migrate"); len(got) != 3 || got[0].Message != "boom" {
		t.Fatalf("entries = %+v", got)
	}
	if got := failureLogEntries(conds, helperKindSidecar, "migrate"); got != nil {
		t.Fatalf("other kind got entries %+v", got)
	}
	svc := &store.DesiredService{Name: "web", Sidecars: []spec.Sidecar{{Name: "proxy"}}}
	if !helperDeclared(svc, helperKindSidecar, "proxy") || helperDeclared(svc, helperKindInit, "proxy") || helperDeclared(svc, helperKindSidecar, "db-main") {
		t.Fatal("only declared helpers may be read")
	}
}

func TestHelperEntriesFollowLogRules(t *testing.T) {
	rules := []telemetry.PipelineRule{
		{Kind: telemetry.PipelineDrop, Pattern: "healthz"},
		{Kind: telemetry.PipelineRedact, Pattern: `cust-\d+`},
	}
	got, err := redactHelperEntries(rules, []telemetry.LogEntry{
		{Stream: "stdout", Message: "GET /healthz"},
		{Stream: "stdout", Message: "order for cust-4411"},
	})
	if err != nil || len(got) != 1 || strings.Contains(got[0].Message, "cust-4411") {
		t.Fatalf("got %+v, err %v", got, err)
	}
	if _, err := redactHelperEntries([]telemetry.PipelineRule{{Kind: telemetry.PipelineDrop, Pattern: "("}}, got); err == nil {
		t.Fatal("unusable rules must fail, not pass lines through")
	}
}
