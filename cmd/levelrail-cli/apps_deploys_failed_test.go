package main

import (
	"strings"
	"testing"
)

func TestPrintFailedDeploysTableNext(t *testing.T) {
	row := func(app, id string) string {
		return outageAttempt(id, app, "r/"+app+":2", "image", "failed", "succeeded", "registry_rate_limited", true)
	}
	rows := []string{row("api", "d1"), row("web", "d2")}
	for _, n := range []string{"c", "d", "e", "f"} {
		rows = append(rows, row(n, "d-"+n))
	}
	var seen []string
	url := actionServer(t, map[string]string{"GET /api/v1/deploys/failed": "[" + strings.Join(rows, ",") + "]"}, &seen)
	code, out, errOut := runCLI("apps", "deploys", "failed", "--api-url", url, "--token", "t")
	if code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"apps deploys show api d1\n", "apps deploys show web d2\n", "1 more failed apps"} {
		if !strings.Contains(out, want) {
			t.Errorf("output misses %q:\n%s", want, out)
		}
	}
	if n := strings.Count(out, "explain registry_rate_limited"); n != 1 {
		t.Errorf("explain hint printed %d times, want 1:\n%s", n, out)
	}
	if strings.Contains(out, "show f d-f") {
		t.Errorf("next lines not capped:\n%s", out)
	}
}
