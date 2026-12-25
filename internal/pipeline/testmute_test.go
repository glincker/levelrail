package pipeline

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestMutedTestsExcuseOnlyTheirOwnFailures(t *testing.T) {
	const yamlText = `
version: 1
name: ci
on: {manual: {}}
jobs:
  t:
    image: alpine
    reports: [{type: junit, path: out/r.xml}]
    steps:
      - uses: test
        with: {command: run-tests}
`
	const flaky = `<testsuite><testcase name="flaky"><failure/></testcase><testcase name="ok"/></testsuite>`
	const fresh, stale = 2000, 1000
	tests := []struct {
		name   string
		doc    string
		exit   int
		mtime  int64
		muteOn string
		expiry time.Duration
		yaml   string
		// base is the report of an earlier passing run, "" for the usual one, "none" for no such run.
		base string
		want string
	}{
		{name: "muted only failure passes", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusSucceeded},
		{name: "expired mute", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: -time.Hour, want: store.PipelineStatusFailed},
		{name: "another test failed too", doc: `<testsuite><testcase name="flaky"><failure/></testcase><testcase name="real"><failure/></testcase></testsuite>`, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusFailed},
		{name: "suite level error", doc: `<testsuite><error/><testcase name="flaky"><failure/></testcase></testsuite>`, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusFailed},
		{name: "crash exit code", doc: flaky, exit: 137, mtime: fresh, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusFailed},
		{name: "stale report", doc: flaky, exit: 1, mtime: stale, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusFailed},
		{name: "no report", doc: "", exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusFailed},
		{name: "broken report", doc: `<testsuite><testcase name="flaky"><failure/>`, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, want: store.PipelineStatusFailed},
		{name: "step after the tests did not run", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, yaml: yamlText + "      - run: build-image\n", want: store.PipelineStatusFailed},
		{name: "run step", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, yaml: strings.Replace(yamlText, "- uses: test\n        with: {command: run-tests}", "- run: run-tests", 1), want: store.PipelineStatusFailed},
		{name: "chained command", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, yaml: strings.Replace(yamlText, "command: run-tests", "command: run-tests && build", 1), want: store.PipelineStatusFailed},
		{name: "test missing from the report", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, base: `<testsuite><testcase name="flaky"/><testcase name="ok"/><testcase name="later"/></testsuite>`, want: store.PipelineStatusFailed},
		{name: "fewer cases of the same name", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, base: `<testsuite><testcase name="flaky"/><testcase name="ok"/><testcase name="ok"/></testsuite>`, want: store.PipelineStatusFailed},
		{name: "no complete run to compare with", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, base: "none", want: store.PipelineStatusFailed},
		{name: "earlier step failed", doc: flaky, exit: 1, mtime: fresh, muteOn: "flaky", expiry: time.Hour, yaml: strings.Replace(yamlText, "- uses: test", "- run: exit 3\n      - uses: test\n        if: always()", 1), want: store.PipelineStatusFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			baseline := true
			hs := newHarness(t, func(s string) execResult {
				switch {
				case strings.Contains(s, "date +%s"):
					return execResult{Output: "1000\n"}
				case baseline:
					return execResult{}
				case strings.Contains(s, "run-tests"):
					return execResult{Exit: tc.exit}
				case strings.Contains(s, "exit 3"):
					return execResult{Exit: 3}
				}
				return execResult{}
			})
			hs.rt.copyOut = func(context.Context, string, string, int64) (io.ReadCloser, docker.PathStat, error) {
				var buf bytes.Buffer
				tw := tar.NewWriter(&buf)
				doc := tc.doc
				if baseline {
					doc = tc.base
				}
				if doc != "" {
					_ = tw.WriteHeader(&tar.Header{Name: "r.xml", Mode: 0o600, Size: int64(len(doc)), Typeflag: tar.TypeReg, ModTime: time.Unix(tc.mtime, 0)})
					_, _ = tw.Write([]byte(doc))
				}
				_ = tw.Close()
				return io.NopCloser(&buf), docker.PathStat{}, nil
			}
			if tc.base == "" {
				tc.base = `<testsuite><testcase name="flaky"/><testcase name="ok"/></testsuite>`
			}
			text := tc.yaml
			if text == "" {
				text = yamlText
			}
			p := hs.save(text)
			now := time.Now()
			if _, err := hs.db.SavePipelineTestMute(context.Background(), store.PipelineTestMute{PipelineID: p.ID, JobKey: "t", Name: tc.muteOn, Reason: "r", CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(tc.expiry)}); err != nil {
				t.Fatal(err)
			}
			if tc.base != "none" {
				if r := hs.done(hs.start(p, StartOptions{Ref: "refs/heads/main", SHA: "abc"}).ID); r.Status != store.PipelineStatusSucceeded {
					t.Fatalf("earlier run = %s: %s", r.Status, hs.dump(r.ID))
				}
			}
			baseline = false
			r := hs.start(p, StartOptions{Ref: "refs/heads/main", SHA: "abc"})
			hs.done(r.ID)
			job := hs.jobs(r.ID)["t"]
			if job.Status != tc.want {
				t.Fatalf("job = %s %q, want %s\n%s", job.Status, job.Reason, tc.want, hs.logs(r.ID))
			}
			if tc.want == store.PipelineStatusSucceeded && !strings.Contains(job.Reason, "1 muted test failure(s) were excused: flaky") {
				t.Fatalf("a muted pass must say so, reason = %q", job.Reason)
			}
		})
	}
}

func TestSimpleCommand(t *testing.T) {
	for _, ok := range []string{"make test", "  gotestsum --junitfile out/r.xml ./...\n", "CI=1 pytest -k 'a b'", "npm test > out.log"} {
		if !simpleCommand(ok) {
			t.Errorf("refused %q", ok)
		}
	}
	for _, bad := range []string{"", " \n", "a\nb", "a\rb", "a; b", "a && b", "a & b", "a || b", "a | b", "a `b`", "a $(b)", "(a)", "f() (a)", "a <(b)", "! a", "if a; then b; fi", "{ a; }"} {
		if simpleCommand(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}
