package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunSelftest(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var undone []string
	undo := func(name string) func(context.Context) error {
		return func(c context.Context) error {
			undone = append(undone, name)
			return c.Err()
		}
	}
	rep := runSelftest(ctx, []selftestStep{
		{id: "ok", run: func(_ context.Context, r *selftestRun) (string, error) {
			r.cleanup("undo-ok", "", undo("ok"))
			return "fine", nil
		}},
		{id: "skip", run: func(context.Context, *selftestRun) (string, error) {
			return "", selftestSkip{reason: "no target", fix: "add one"}
		}},
		{id: "bad", fix: "repair it", run: func(_ context.Context, r *selftestRun) (string, error) {
			r.cleanup("undo-bad", "", undo("bad"))
			cancel()
			return "", errors.New("broke")
		}},
	})
	if rep.OK || len(rep.Steps) != 3 {
		t.Fatalf("report = %+v", rep)
	}
	if got := strings.Join(undone, ","); got != "bad,ok" {
		t.Fatalf("cleanup order = %q", got)
	}
	var out bytes.Buffer
	printSelftest(&out, rep)
	for _, want := range []string{"pass    ok", "skipped skip", "fix: add one", "fail    bad", "fix: repair it"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %q", want, out.String())
		}
	}
}
