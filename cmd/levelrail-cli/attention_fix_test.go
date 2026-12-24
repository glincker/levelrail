package main

import (
	"strings"
	"testing"
)

func TestAttentionFix_DoctorNeedsYes(t *testing.T) {
	var seen []string
	fix := `{"id":"disk.reclaim","check_id":"disk_space","kind":"auto","risk":"safe","title":"Clean up","changes":[{"label":"old images"}],"attempts":[]}`
	url := actionServer(t, map[string]string{
		"GET /api/v1/system/doctor":               `{"checks":[{"name":"Disk","code":"disk_space","status":"fail","message":"full"}]}`,
		"GET /api/v1/fixes":                       `{"fixes":[` + fix + `]}`,
		"POST /api/v1/fixes/disk.reclaim/preview": fix,
		"POST /api/v1/fixes/disk.reclaim/apply":   `{"outcome":"fixed","detail":"freed"}`,
	}, &seen)
	args := []string{"attention", "fix", "doctor:Disk", "--api-url", url, "--token", "t"}

	code, _, errOut := runCLI(args...)
	if code == exitOK || !strings.Contains(errOut, "old images") || strings.Contains(strings.Join(seen, ","), "/apply") {
		t.Fatalf("without --yes: code %d err %q seen %v", code, errOut, seen)
	}
	code, out, errOut := runCLI(append(args, "--yes")...)
	if code != exitOK || !strings.Contains(out, "fixed: freed") {
		t.Fatalf("apply: code %d out %q err %q", code, out, errOut)
	}
	if code, _, _ = runCLI("attention", "fix", "doctor:Nope", "--api-url", url, "--token", "t"); code == exitOK {
		t.Fatal("an unknown id must be refused")
	}
}
