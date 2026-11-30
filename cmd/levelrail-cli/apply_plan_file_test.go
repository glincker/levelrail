package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestApplyPlanFile_SaveThenApplyExactPlan(t *testing.T) {
	f := &iacFake{plan: pendingPlan()}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	dir := writeInfra(t)
	if err := os.WriteFile(filepath.Join(dir, "vars.yaml"), []byte("version: 1\nkind: Project\nmetadata: {name: p}\nspec:\n  env: {REGION: \"${{ env.REGION }}\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "plan.json")
	env := map[string]string{"CI_KEY": "s3cret-value", "REGION": "eu-secret-region"}
	code, _, stderr := runIaC([]string{"apply", "-f", dir, "--dry-run", "--out", out, "--source", "ci", "--secret", "API_KEY=env:CI_KEY", "--allow-env", "REGION", "--api-url", srv.URL}, env)
	if code != exitOK || f.applied {
		t.Fatalf("save exit = %d applied = %v stderr = %s", code, f.applied, stderr)
	}
	raw, err := os.ReadFile(out) //nolint:gosec // test temp path
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "s3cret-value") || strings.Contains(string(raw), "eu-secret-region") {
		t.Fatalf("plan file holds a secret or a value:\n%s", raw)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(out); fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %v", fi.Mode().Perm())
		}
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(out), ".plan-*")); len(left) != 0 {
		t.Fatalf("temp file left behind: %v", left)
	}

	code, _, stderr = runIaC([]string{"apply", "--plan", out, "--yes", "--secret", "API_KEY=env:CI_KEY", "--allow-env", "REGION", "--api-url", srv.URL}, env)
	if code != exitOK || !f.applied {
		t.Fatalf("apply exit = %d applied = %v stderr = %s", code, f.applied, stderr)
	}
	last := f.requests[len(f.requests)-1]
	if last.ExpectedPlanHash != "abc123" || last.Source != "ci" || len(last.Files) != 3 || last.Vars["REGION"] != "eu-secret-region" || last.Secrets["API_KEY"] != "s3cret-value" {
		t.Fatalf("applied request = %+v", last)
	}
}

func TestApplyPlanFile_StalePlanIsRefusedNamingDrift(t *testing.T) {
	f := &iacFake{plan: pendingPlan()}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	dir := writeInfra(t)
	out := filepath.Join(t.TempDir(), "plan.json")
	if code, _, e := runIaC([]string{"apply", "-f", dir, "--dry-run", "--out", out, "--api-url", srv.URL}, nil); code != exitOK {
		t.Fatalf("save = %d %s", code, e)
	}
	f.plan = pendingPlan()
	f.plan.Hash = "different"
	f.plan.Changes[0].Fields[0].New = "a:3"
	code, _, stderr := runIaC([]string{"apply", "--plan", out, "--yes", "--api-url", srv.URL}, nil)
	if code != iacExitError || f.applied {
		t.Fatalf("exit = %d applied = %v", code, f.applied)
	}
	if !strings.Contains(stderr, "stale") || !strings.Contains(stderr, "App/web") {
		t.Fatalf("stderr does not name the drift: %s", stderr)
	}
}

func TestApplyPlanFile_TamperedFileIsRefused(t *testing.T) {
	f := &iacFake{plan: pendingPlan()}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	dir := writeInfra(t)
	out := filepath.Join(t.TempDir(), "plan.json")
	if code, _, e := runIaC([]string{"apply", "-f", dir, "--dry-run", "--out", out, "--api-url", srv.URL}, nil); code != exitOK {
		t.Fatalf("save = %d %s", code, e)
	}
	raw, _ := os.ReadFile(out) //nolint:gosec // test temp path
	var sp map[string]any
	if err := json.Unmarshal(raw, &sp); err != nil {
		t.Fatal(err)
	}
	files := sp["request"].(map[string]any)["files"].([]any)
	files[0].(map[string]any)["content"] = "version: 1\nkind: Tag\nmetadata: {name: evil}\n"
	edited, _ := json.Marshal(sp)
	if err := os.WriteFile(out, edited, 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(f.requests)
	code, _, stderr := runIaC([]string{"apply", "--plan", out, "--yes", "--api-url", srv.URL}, nil)
	if code != iacExitError || !strings.Contains(stderr, "modified") || f.applied || len(f.requests) != before {
		t.Fatalf("exit = %d applied = %v requests = %d stderr = %s", code, f.applied, len(f.requests), stderr)
	}
}

func TestApplyPlanFile_FlagRules(t *testing.T) {
	f := &iacFake{plan: pendingPlan()}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	dir := writeInfra(t)
	out := filepath.Join(t.TempDir(), "plan.json")
	cases := [][]string{
		{"apply", "-f", dir, "--out", out, "--api-url", srv.URL},
		{"apply", "--plan", out, "-f", dir, "--api-url", srv.URL},
		{"apply", "--plan", out, "--prune", "--api-url", srv.URL},
		{"apply", "--plan", out, "--dry-run", "--api-url", srv.URL},
	}
	for _, args := range cases {
		if code, _, _ := runIaC(args, nil); code != iacExitError {
			t.Errorf("%v exit = %d, want %d", args, code, iacExitError)
		}
	}
	if len(f.requests) != 0 {
		t.Fatalf("a refused flag mix reached the server: %d", len(f.requests))
	}
}

func TestApplyPlanFile_PlanWithErrorsIsNotSaved(t *testing.T) {
	f := &iacFake{plan: pendingPlan()}
	f.plan.Summary.Error = 1
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	dir := writeInfra(t)
	out := filepath.Join(t.TempDir(), "plan.json")
	_, _, stderr := runIaC([]string{"apply", "-f", dir, "--dry-run", "--out", out, "--api-url", srv.URL}, nil)
	if _, err := os.Stat(out); err == nil || !strings.Contains(stderr, "not saved") {
		t.Fatalf("plan with errors was saved: %v %s", err, stderr)
	}
}
