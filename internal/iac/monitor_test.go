package iac

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/monitor"
)

func TestMonitorBuildRejectsAndKeepsSecretsOut(t *testing.T) {
	issuesOf := func(spec string) string {
		doc := "version: 1\nkind: Monitor\nmetadata: {name: m}\nspec: " + spec + "\n"
		docs, issues := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte(doc)}})
		if len(issues) == 0 {
			_, issues = Build(docs, Options{})
		}
		got := ""
		for _, i := range issues {
			got += i.Path + ": " + i.Message + "\n"
		}
		return got
	}
	got := issuesOf(`{type: http, url: ftp://x, expect: ["9"]}`)
	for _, want := range []string{"url starting", "interval is required", "status or a range"} {
		if !strings.Contains(got, want) {
			t.Errorf("issues lack %q: %s", want, got)
		}
	}
	// The schema rejects an empty secretRef before Build runs.
	got = issuesOf(`{type: http, url: https://x, interval: 60s, headers: {Authorization: {secretRef: ""}}}`)
	if !strings.Contains(got, "spec.headers.Authorization.secretRef") {
		t.Errorf("an empty secretRef must be rejected: %s", got)
	}
}

func TestMonitorLiveFieldsRoundTrip(t *testing.T) {
	sr, err := parseStatusRange("200-399")
	if err != nil {
		t.Fatal(err)
	}
	f := liveMonitorFields(wireMonitor{Kind: "http", Enabled: true, IntervalSeconds: 60, URL: "https://a.test"})
	if f["interval"] != "1m" || f["url"] != "https://a.test" {
		t.Fatalf("fields %v", f)
	}
	if out := formatStatusRanges([]monitor.StatusRange{sr}); out[0] != "200-399" {
		t.Fatalf("ranges %v", out)
	}
}
