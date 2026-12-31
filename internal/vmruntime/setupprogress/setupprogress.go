// Package setupprogress writes setup progress as one JSON object per line, for scripts.
package setupprogress

import (
	"encoding/json"
	"io"
	"regexp"
	"time"
)

// Step is one stage of VM setup.
type Step string

// Steps, in order.
const (
	StepCheck    Step = "check"
	StepDownload Step = "download"
	StepCreate   Step = "create"
	StepBoot     Step = "boot"
	StepInstall  Step = "install"
	StepIsolate  Step = "isolation_check"
	StepReady    Step = "ready"
)

// Code is the fixed final result.
type Code string

// Codes and their exit codes are part of the script contract: add, never renumber.
const (
	CodeOK        Code = "ok"
	CodeFailed    Code = "failed"
	CodePreflight Code = "preflight_failed"
	CodeDownload  Code = "download_failed"
	CodeBoot      Code = "boot_failed"
	CodeInstall   Code = "install_failed"
	CodeIsolation Code = "isolation_failed"
)

var exitCodes = map[Code]int{
	CodeOK: 0, CodeFailed: 1, CodePreflight: 10, CodeDownload: 11, CodeBoot: 12, CodeInstall: 13, CodeIsolation: 14,
}

var stepCodes = map[Step]Code{
	StepCheck: CodePreflight, StepDownload: CodeDownload, StepBoot: CodeBoot, StepInstall: CodeInstall, StepIsolate: CodeIsolation,
}

// Links, tokens and codes must never reach a script log.
var secretRe = regexp.MustCompile(`(?i)(https?://[^\s"]*[?#][^\s"]*|\b(token|code|password|secret)\b[=: ]+[^\s"]+|\b[A-Za-z0-9_-]{32,}\b)`)

type line struct {
	Type    string `json:"type"`
	Step    Step   `json:"step,omitempty"`
	Code    Code   `json:"code,omitempty"`
	Exit    *int   `json:"exit,omitempty"`
	Message string `json:"message,omitempty"`
	Time    string `json:"time"`
}

// Emitter writes the lines. A nil Emitter does nothing.
type Emitter struct {
	W    io.Writer
	Now  func() time.Time
	step Step
}

// Step records that a stage began.
func (e *Emitter) Step(s Step) {
	// ref: 17ab6f67fced
	if e == nil {
		return
	}
	e.step = s
	e.write(line{Type: "step", Step: s})
}

// Done writes the final result and returns its exit code. The failed step picks the code.
func (e *Emitter) Done(err error) int {
	code, message := CodeOK, ""
	if err != nil {
		code, message = CodeFailed, secretRe.ReplaceAllString(err.Error(), "[removed]")
		if e != nil {
			if c, ok := stepCodes[e.step]; ok {
				code = c
			}
		}
	}
	exit := exitCodes[code]
	if e != nil {
		e.write(line{Type: "result", Code: code, Exit: &exit, Message: message})
	}
	return exit
}

func (e *Emitter) write(l line) {
	now := time.Now
	if e.Now != nil {
		now = e.Now
	}
	l.Time = now().UTC().Format(time.RFC3339)
	// A broken pipe must not stop setup.
	_ = json.NewEncoder(e.W).Encode(l)
}
