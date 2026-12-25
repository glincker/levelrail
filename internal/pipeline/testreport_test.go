package pipeline

import (
	"archive/tar"
	"bytes"
	"context"
	"github.com/glincker/levelrail/internal/docker"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestJUnitParse(t *testing.T) {
	rep := &store.PipelineTestReport{}
	b := &reportBuilder{rep: rep, lim: TestReportLimits{MaxCases: 3, MaxFailures: 1}, mask: func(s string) string { return strings.ReplaceAll(s, "hunter22", "***") }}
	doc := `<testsuites><testsuite name="s"><testcase name="ok" time="0.5"/>
<testcase classname="c" name="bad"><failure message="got hunter22">trace hunter22</failure></testcase>
<testcase name="skip"><skipped/></testcase><testcase name="over"><error/></testcase></testsuite></testsuites>`
	if err := b.parseJUnit([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	if rep.Total != 3 || rep.Failed != 1 || rep.Skipped != 1 || !rep.Truncated || rep.DurationMS != 500 {
		t.Fatalf("report: %+v", rep)
	}
	if f := rep.Failures[0]; f.Message != "got ***" || f.Detail != "trace ***" || f.Suite != "s" {
		t.Fatalf("failure: %+v", f)
	}
	for _, bad := range []string{
		`<!DOCTYPE x [<!ENTITY a "aaaa">]><testsuite/>`,
		`<testsuite><testcase name="&a;"/></testsuite>`,
		strings.Repeat("<a>", maxReportDepth+1),
		"",
		"<!-- nothing -->",
		`<html><body/></html>`,
	} {
		if err := b.parseJUnit([]byte(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestJUnitSuiteCountsMustMatchCases(t *testing.T) {
	const failed = `<testcase name="a"><failure/></testcase>`
	for doc, unreliable := range map[string]bool{
		`<testsuite failures="1" errors="0">` + failed + `</testsuite>`:                                        false,
		`<testsuites failures="1"><testsuite failures="1">` + failed + `</testsuite><testsuite/></testsuites>`: false,
		`<testsuite failures="2">` + failed + `</testsuite>`:                                                   true,
		`<testsuite failures="1" errors="1">` + failed + `</testsuite>`:                                        true,
		`<testsuites errors="2"><testsuite>` + failed + `</testsuite></testsuites>`:                            true,
		`<testsuites><testsuite>` + failed + `</testsuite><testsuite failures="1"></testsuite></testsuites>`:   true,
		`<testsuite failures="-1">` + failed + `</testsuite>`:                                                  true,
	} {
		b := &reportBuilder{rep: &store.PipelineTestReport{}, lim: TestReportLimits{MaxCases: 9, MaxFailures: 9}, mask: func(s string) string { return s }}
		if err := b.parseJUnit([]byte(doc)); err != nil {
			t.Fatalf("%s: %v", doc, err)
		}
		if b.unreliable != unreliable {
			t.Errorf("%s: unreliable = %v, want %v", doc, b.unreliable, unreliable)
		}
	}
}

func TestJUnitMaskSurvivesControlCharacters(t *testing.T) {
	rep := &store.PipelineTestReport{}
	b := &reportBuilder{rep: rep, lim: TestReportLimits{MaxCases: 9, MaxFailures: 9}, mask: func(s string) string {
		return strings.ReplaceAll(strings.ReplaceAll(s, "hunter22", "***"), "line1\r\nline2", "***")
	}}
	doc := `<testsuite><testcase name="hun&#13;ter22"><failure message="hun&#x7f;ter22 hun&#x85;ter22">hun&#x200b;ter22 line1&#13;&#10;line2</failure></testcase></testsuite>`
	if err := b.parseJUnit([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	if f := rep.Failures[0]; f.Name != "***" || f.Message != "*** ***" || f.Detail != "*** ***" {
		t.Fatalf("failure: %+v", f)
	}
}

func TestJUnitReportPath(t *testing.T) {
	for _, ok := range []string{"reports/*.xml", "junit.xml", "a/b/TEST-?.xml"} {
		if _, _, err := splitReportPath(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/etc/*.xml", "../x.xml", "a/../../x.xml", "*/x.xml", "*.xml", "a/[.xml", "~/x.xml"} {
		if _, _, err := splitReportPath(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestJUnitHistoryCases(t *testing.T) {
	b := &reportBuilder{rep: &store.PipelineTestReport{}, history: true, lim: TestReportLimits{MaxCases: 9},
		mask: func(s string) string { return strings.ReplaceAll(s, "hunter22", "***") }}
	doc := `<testsuite name="s"><testcase classname="c" name="ok hunter22" time="1.5"/><testcase name="flaked"><flakyFailure/></testcase>
<testcase name="bad"><error/></testcase><testcase name="skip"><skipped/></testcase></testsuite>`
	if err := b.parseJUnit([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	want := []store.PipelineTestCase{
		{Suite: "s", Class: "c", Name: "ok ***", Status: store.TestPassed, DurationMS: 1500},
		{Suite: "s", Name: "flaked", Status: store.TestPassed, Mixed: true},
		{Suite: "s", Name: "bad", Status: store.TestErrored},
		{Suite: "s", Name: "skip", Status: store.TestSkipped},
	}
	if !slices.Equal(b.cases, want) {
		t.Fatalf("cases: %+v", b.cases)
	}
}

func TestHistoryRecordedOnlyForTrustedRuns(t *testing.T) {
	const yamlText = `
version: 1
name: ci
on:
  manual: {}
  pull_request: {secrets: none}
jobs:
  t:
    image: alpine
    reports: [{type: junit, path: out/r.xml}]
    steps:
      - run: echo hi
`
	doc := `<testsuite name="s"><testcase name="ok"/></testsuite>`
	hs := newHarness(t, okHandler)
	hs.rt.copyOut = func(context.Context, string, string, int64) (io.ReadCloser, docker.PathStat, error) {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		_ = tw.WriteHeader(&tar.Header{Name: "r.xml", Mode: 0o600, Size: int64(len(doc)), Typeflag: tar.TypeReg})
		_, _ = tw.Write([]byte(doc))
		_ = tw.Close()
		return io.NopCloser(&buf), docker.PathStat{}, nil
	}
	p := hs.save(yamlText)
	count := func(opt StartOptions) int {
		r := hs.start(p, opt)
		if got := hs.done(r.ID); got.Status != store.PipelineStatusSucceeded {
			t.Fatalf("status=%s %s", got.Status, hs.dump(r.ID))
		}
		n := 0
		if _, err := hs.db.ScanPipelineTestHistory(context.Background(), p.ID, store.PipelineTestFilter{}, func(_ store.PipelineTest, o []store.PipelineTestObservation) { n += len(o) }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc"}); n != 0 {
		t.Fatalf("restricted run recorded %d results", n)
	}
	if n := count(StartOptions{Ref: "refs/heads/main", SHA: "abc"}); n != 1 {
		t.Fatalf("trusted run recorded %d results", n)
	}
}
