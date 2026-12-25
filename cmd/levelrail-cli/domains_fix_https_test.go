package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestFindHTTPSFix(t *testing.T) {
	rep := apiclient.HTTPSCheck{Findings: []apiclient.HTTPSFinding{
		{ID: "caa", Fix: &apiclient.HTTPSFix{ID: "add_caa_record_hint", API: "POST /api/v1/dns/zones/example.com/records"}},
		{ID: "proxy", Fix: &apiclient.HTTPSFix{ID: "switch_proxy_mode_hint"}},
		{ID: "coverage", Fix: &apiclient.HTTPSFix{ID: "use_own_certificate", API: "POST /api/v1/tls/library"}},
	}}
	for id, want := range map[string]bool{"caa": true, "add_caa_record_hint": true, "proxy": false, "coverage": false, "nope": false} {
		if _, got := findHTTPSFix(rep, id); got != want {
			t.Errorf("findHTTPSFix(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestHTTPSWriteQuestionNamesZoneAndHosts(t *testing.T) {
	got := httpsWriteQuestion(apiclient.HTTPSFix{Label: "Set Full (strict)", Zone: "example.com", Hosts: []string{"a.example.com", "b.example.com"}})
	for _, want := range []string{"zone example.com", "a.example.com, b.example.com"} {
		if !strings.Contains(got, want) {
			t.Errorf("question %q lacks %q", got, want)
		}
	}
	if got := httpsWriteQuestion(apiclient.HTTPSFix{Label: "Add the CAA record"}); got != "Add the CAA record" {
		t.Errorf("question = %q", got)
	}
}
