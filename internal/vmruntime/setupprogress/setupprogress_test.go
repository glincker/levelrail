package setupprogress

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestFailureEndsWithAResultAndNoSecret(t *testing.T) {
	var buf bytes.Buffer
	e := &Emitter{W: &buf}
	e.Step(StepBoot)
	exit := e.Done(errors.New("open http://x.localhost/login#setup=abc123 token=zzz"))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	var last struct {
		Type, Code string
		Exit       int
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatal(err)
	}
	if exit != 12 || last.Exit != 12 || last.Type != "result" || last.Code != string(CodeBoot) {
		t.Fatalf("exit %d, last %+v", exit, last)
	}
	if out := buf.String(); strings.Contains(out, "abc123") || strings.Contains(out, "zzz") {
		t.Fatalf("secret leaked: %s", out)
	}
}
