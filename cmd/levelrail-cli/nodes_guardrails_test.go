package main

import (
	"strings"
	"testing"
)

func TestRun_NodesGuardrailsSetKeepsOtherSettings(t *testing.T) {
	srv, got := newRecordingServer(t, `{"node_id":"n1","settings":{"disk_warn_free_pct":20,"mem_warn_avail_pct":15,"auto_clean":true}}`)
	out, _ := runCLIExpectOK(t, []string{"nodes", "guardrails", "set", "n1", "--disk-crit-free-pct", "5", "--mem-warn-avail-pct", "default", "--api-url", srv.URL})
	if len(*got) != 2 || (*got)[1].method != "PUT" || (*got)[1].path != "/api/v1/nodes/n1/guardrails" {
		t.Fatalf("requests = %+v", *got)
	}
	for _, want := range []string{`"disk_warn_free_pct":20`, `"disk_crit_free_pct":5`, `"mem_warn_avail_pct":null`, `"auto_clean":true`} {
		if !strings.Contains((*got)[1].body, want) {
			t.Errorf("body %s lacks %s", (*got)[1].body, want)
		}
	}
	if !strings.Contains(out, "nodes capacity n1") {
		t.Errorf("stdout = %q", out)
	}
	if _, code := runCLICode([]string{"nodes", "guardrails", "set", "n1", "--api-url", srv.URL}); code != exitValidation {
		t.Errorf("no flags: exit %d", code)
	}
}
