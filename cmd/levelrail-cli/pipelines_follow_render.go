package main

import (
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// followRenderer prints one line per job state change and prefixes log lines
// with the job key. In JSON mode typed events go out in an envelope and log
// lines keep their plain shape.
type followRenderer struct {
	out     io.Writer
	jsonOut bool
	seen    map[string]string
}

func newFollowRenderer(out io.Writer, jsonOut bool) *followRenderer {
	return &followRenderer{out: out, jsonOut: jsonOut, seen: map[string]string{}}
}

func (r *followRenderer) handle(ev apiclient.PipelineStreamEvent) error {
	if r.jsonOut {
		if ev.Line != nil {
			return writeJSONLine(r.out, ev.Line)
		}
		return writeJSONLine(r.out, map[string]any{"event": ev.Name, "data": ev.Raw})
	}
	switch {
	case ev.Line != nil:
		_, err := fmt.Fprintf(r.out, "[%s] %s\n", ev.Line.Job, safeLogText(ev.Line.Line))
		return err
	case ev.Stage != nil:
		return r.stage(*ev.Stage)
	case ev.Cache != nil:
		return r.once("cache:"+ev.Cache.Job, ev.Cache.Cache.State, "%s: cache %s\n", ev.Cache.Job, cacheSummary(ev.Cache.Cache.State, ev.Cache.Cache.Cached, ev.Cache.Cache.Vertices, ev.Cache.Cache.MissStep, ev.Cache.Cache.MissCause))
	}
	return nil
}

func (r *followRenderer) stage(s apiclient.PipelineStageEvent) error {
	line := s.Status
	if s.DurationMS > 0 && s.Status != "pending" {
		line += " in " + (time.Duration(s.DurationMS) * time.Millisecond).Round(100*time.Millisecond).String()
	}
	if s.Node != "" {
		line += " on " + s.Node
		if s.NodeWhy != "" {
			line += " (" + s.NodeWhy + ")"
		}
	}
	label := s.Job
	if s.StageName != "" {
		label = s.StageName + "/" + s.Job
	}
	return r.once("job:"+s.Job, line, "%s: %s\n", label, line)
}

// once prints only when the state for key changed, so reconnects do not repeat lines.
func (r *followRenderer) once(key, state, format string, args ...any) error {
	if r.seen[key] == state {
		return nil
	}
	r.seen[key] = state
	_, err := fmt.Fprintf(r.out, "== "+format, args...)
	return err
}

// cacheSummary adds the hit count and the first miss with its cause to the state.
func cacheSummary(state string, cached, total int, missStep, cause string) string {
	out := state
	if total > 0 {
		out += fmt.Sprintf(" (%d of %d steps)", cached, total)
	}
	if missStep != "" {
		out += ": " + missStep
		if cause != "" {
			out += ", " + cause
		}
	}
	return out
}
