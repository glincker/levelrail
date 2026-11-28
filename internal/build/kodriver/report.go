package kodriver

import (
	"bytes"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploytrace"
)

const tailLines = 8

// stampRe strips the date and time ko's logger puts in front of each line.
var stampRe = regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} `)

var stageLabels = map[string]string{
	deploytrace.StageSource: "Source and base image",
	deploytrace.StageBuild:  "Build",
	deploytrace.StageExport: "Export image",
	deploytrace.StagePush:   "Deliver image",
}

// reporter turns ko output lines into ordered stage and log events. ko has no layer cache lines, so cache state stays unknown.
type reporter struct {
	mu       sync.Mutex
	progress func(build.ProgressEvent)
	stage    string
	rank     int
	recent   []string
}

func newReporter(progress func(build.ProgressEvent)) *reporter {
	r := &reporter{progress: progress, rank: -1}
	r.start(deploytrace.StageSource)
	return r
}

func rankOf(stage string) int {
	for i, s := range deploytrace.StageOrder {
		if s == stage {
			return i
		}
	}
	return -1
}

func (r *reporter) start(stage string) {
	r.stage, r.rank = stage, rankOf(stage)
	label := stageLabels[stage]
	r.progress(build.ProgressEvent{Step: label, Stage: stage, StageLabel: label})
}

func (r *reporter) end(errMsg string) {
	if r.stage == "" {
		return
	}
	label := stageLabels[r.stage]
	r.progress(build.ProgressEvent{Step: label, Stage: r.stage, StageLabel: label, Completed: true, Error: errMsg, CacheState: build.CacheStateUnknown})
	r.stage = ""
}

// advance moves to stage, never backwards.
func (r *reporter) advance(stage string) {
	if r.stage == stage || rankOf(stage) < r.rank {
		return
	}
	r.end("")
	r.start(stage)
}

func (r *reporter) line(text, stream string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	text = strings.TrimRight(text, "\r\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	r.recent = append(r.recent, text)
	if len(r.recent) > tailLines {
		r.recent = r.recent[1:]
	}
	switch body := stampRe.ReplaceAllString(text, ""); {
	case strings.HasPrefix(body, "Building "):
		r.advance(deploytrace.StageBuild)
	case strings.HasPrefix(body, "Publishing "), strings.HasPrefix(body, "Pushing "):
		r.advance(deploytrace.StagePush)
	case strings.HasPrefix(body, "Loading "), strings.HasPrefix(body, "Saving "), strings.HasPrefix(body, "Tarball "):
		r.advance(deploytrace.StageExport)
	}
	if r.stage == "" {
		r.start(deploytrace.StageExport)
	}
	r.progress(build.ProgressEvent{Step: stageLabels[r.stage], Log: text, Stream: stream, Stage: r.stage, StageLabel: stageLabels[r.stage]})
}

func (r *reporter) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.end(err.Error())
}

// done closes the open stage after a clean exit, passing through export so every build reports one.
func (r *reporter) done() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rank < rankOf(deploytrace.StageExport) {
		r.advance(deploytrace.StageExport)
	}
	r.end("")
}

func (r *reporter) tail() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.recent, "; ")
}

func (r *reporter) stdout() io.Writer { return &lineWriter{emit: r.line, stream: "stdout"} }
func (r *reporter) stderr() io.Writer { return &lineWriter{emit: r.line, stream: "stderr"} }

type lineWriter struct {
	emit   func(text, stream string)
	stream string
	buf    bytes.Buffer
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		i := bytes.IndexByte(w.buf.Bytes(), '\n')
		if i < 0 {
			break
		}
		w.emit(string(w.buf.Next(i+1)), w.stream)
	}
	return len(p), nil
}
