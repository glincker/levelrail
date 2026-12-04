package pipeline

import (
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
	} {
		if err := b.parseJUnit([]byte(bad)); err == nil {
			t.Fatalf("accepted %q", bad)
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
