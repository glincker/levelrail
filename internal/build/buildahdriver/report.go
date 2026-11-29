package buildahdriver

import (
	"bytes"
	"io"
	"regexp"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploytrace"
)

var (
	stepRe  = regexp.MustCompile(`^STEP (\d+)/(\d+):\s*(.*)$`)
	cacheRe = regexp.MustCompile(`^--> Using cache\b`)
)

const tailLines = 8

var stageLabels = map[string]string{
	deploytrace.StageSource:  "Source and base image",
	deploytrace.StageInstall: "Install dependencies",
	deploytrace.StageBuild:   "Build",
	deploytrace.StageExport:  "Export image",
	deploytrace.StagePush:    "Deliver image",
}

// reporter turns Buildah output lines into ordered stage, cache and log events.
type reporter struct {
	mu       sync.Mutex
	progress func(build.ProgressEvent)
	stage    string
	rank     int
	// pending is a cache-eligible step still waiting for its cache verdict.
	pending       bool
	hits, misses  int
	recent        []string
	exportStarted bool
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
	r.stage = stage
	r.rank = rankOf(stage)
	r.hits, r.misses, r.pending = 0, 0, false
	label := stageLabels[stage]
	r.progress(build.ProgressEvent{Step: label, Stage: stage, StageLabel: label})
}

func (r *reporter) cacheState() string {
	r.settle()
	switch {
	case r.hits > 0 && r.misses == 0:
		return build.CacheStateHit
	case r.hits == 0 && r.misses > 0:
		return build.CacheStateMiss
	case r.hits > 0:
		return build.CacheStatePartial
	}
	return build.CacheStateUnknown
}

// settle counts a step with no cache line after it as a miss.
func (r *reporter) settle() {
	if r.pending {
		r.misses++
		r.pending = false
	}
}

func (r *reporter) end(errMsg string) {
	if r.stage == "" {
		return
	}
	label := stageLabels[r.stage]
	r.progress(build.ProgressEvent{Step: label, Stage: r.stage, StageLabel: label, Completed: true, Error: errMsg, CacheState: r.cacheState()})
	r.stage = ""
}

func (r *reporter) advance(stage string) {
	if r.stage == stage {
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
	if !isBenignNoise(text) {
		r.recent = append(r.recent, text)
		if len(r.recent) > tailLines {
			r.recent = r.recent[1:]
		}
	}
	switch m := stepRe.FindStringSubmatch(text); {
	case m != nil:
		r.step(m[3])
	case cacheRe.MatchString(text):
		if r.pending {
			r.hits++
			r.pending = false
		}
	case strings.HasPrefix(text, "COMMIT"):
		r.exportStarted = true
		r.advance(deploytrace.StageExport)
	}
	if r.stage == "" {
		r.start(deploytrace.StageExport)
	}
	r.progress(build.ProgressEvent{Step: stageLabels[r.stage], Log: text, Stream: stream, Stage: r.stage, StageLabel: stageLabels[r.stage]})
}

// step moves to the stage a Dockerfile instruction belongs to, never backwards.
func (r *reporter) step(instr string) {
	r.settle()
	stage := deploytrace.StageBuild
	switch fields := strings.Fields(instr); {
	case len(fields) > 0 && strings.EqualFold(fields[0], "FROM"):
		stage = deploytrace.StageSource
	case len(fields) > 0 && strings.EqualFold(fields[0], "RUN"):
		stage = deploytrace.ClassifyStage(instr)
	}
	if stage == deploytrace.StageDetect || stage == deploytrace.StageExport || stage == deploytrace.StagePush {
		stage = deploytrace.StageBuild
	}
	if rankOf(stage) < r.rank {
		stage = r.stage
	}
	r.advance(stage)
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(instr)), "FROM") {
		r.pending = true
	}
}

func (r *reporter) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.end(err.Error())
}

// exportDone closes the build stages after a clean exit.
func (r *reporter) exportDone() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.exportStarted {
		r.advance(deploytrace.StageExport)
	}
	r.end("")
}

// phase runs one delivery stage and emits its start and end around it.
func (r *reporter) phase(stage string, run func(log func(string, string)) error) error {
	r.mu.Lock()
	r.start(stage)
	r.mu.Unlock()
	err := run(r.line)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.end(err.Error())
		return err
	}
	r.end("")
	return nil
}

// isBenignNoise matches the nested runtime's capability warning, repeated per step and never the cause.
func isBenignNoise(text string) bool {
	return strings.Contains(strings.ToLower(text), "raise ambient capability")
}

// tail joins the recent output with the failing step first, so a one-line summary leads with the cause.
func (r *reporter) tail() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var first, rest []string
	for _, l := range r.recent {
		if strings.Contains(l, "error building at STEP") || strings.Contains(l, "exit status") {
			first = append(first, l)
		} else {
			rest = append(rest, l)
		}
	}
	return strings.Join(append(first, rest...), "; ")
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
