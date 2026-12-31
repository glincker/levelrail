package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

// exitWatchDetached follows the shell convention for a run ended by Ctrl-C.
const exitWatchDetached = 130

// watchPhaseNames maps the phase codes the deploy events report to the words people read.
var watchPhaseNames = map[string]string{
	"trigger":   "queued",
	"build":     "building",
	"push":      "pushing",
	"hooks":     "hooks",
	"deploy":    "starting",
	"readiness": "health check",
	"cutover":   "switching traffic",
	"watch":     "watching",
	"outcome":   "finishing",
}

var (
	ansiCSI = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	ansiOSC = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)`)
	ansiEsc = regexp.MustCompile(`\x1b.?`)
)

// sanitizeServerText removes escape sequences and control characters so server text cannot move the cursor or retitle the terminal.
func sanitizeServerText(s string) string {
	s = ansiOSC.ReplaceAllString(s, "")
	s = ansiCSI.ReplaceAllString(s, "")
	s = ansiEsc.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

// safeLogText is sanitizeServerText for log output: line breaks and tabs stay.
func safeLogText(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		cells := strings.Split(l, "\t")
		for j, c := range cells {
			cells[j] = sanitizeServerText(c)
		}
		lines[i] = strings.Join(cells, "\t")
	}
	return strings.Join(lines, "\n")
}

// termWriter strips terminal controls from everything written through it, so server
// text cannot drive the terminal. Never wrap JSON output or our own colored text.
func termWriter(w io.Writer) io.Writer { return termSafe{w} }

type termSafe struct{ w io.Writer }

func (t termSafe) Write(p []byte) (int, error) {
	if _, err := io.WriteString(t.w, safeLogText(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// watchPhase is one phase of a deploy folded from its events.
type watchPhase struct {
	Code   string
	Name   string
	State  string // active, done or failed
	Start  time.Time
	End    time.Time
	Lines  []string
	Errors []string
}

func (p watchPhase) duration() time.Duration { return p.End.Sub(p.Start) }

func watchPhaseName(code string) string {
	if n, ok := watchPhaseNames[code]; ok {
		return n
	}
	return sanitizeServerText(code)
}

// foldWatchEvents is a pure function of the event list: phases in order of first appearance,
// each with its log lines. ended marks the last phase finished when it did not fail.
func foldWatchEvents(events []apiclient.DeployEvent, ended bool) []watchPhase {
	var out []watchPhase
	idx := map[string]int{}
	for _, e := range events {
		i, ok := idx[e.Phase]
		if !ok {
			i = len(out)
			idx[e.Phase] = i
			out = append(out, watchPhase{Code: e.Phase, Name: watchPhaseName(e.Phase), State: "active", Start: e.At})
		}
		p := &out[i]
		if e.At.After(p.End) {
			p.End = e.At
		}
		if e.DurationMS > 0 {
			if end := p.Start.Add(time.Duration(e.DurationMS) * time.Millisecond); end.After(p.End) {
				p.End = end
			}
		}
		if e.Kind == eventKindLog {
			p.Lines = append(p.Lines, sanitizeServerText(e.Detail))
			continue
		}
		if e.Status == eventStatusFailed {
			p.State = "failed"
			p.Errors = append(p.Errors, strings.TrimSpace(sanitizeServerText(e.Title+" "+e.Detail)))
		}
	}
	for i := range out {
		if i+1 < len(out) && out[i+1].Start.After(out[i].End) {
			out[i].End = out[i+1].Start
		}
		if out[i].State == "active" && (i+1 < len(out) || ended) {
			out[i].State = "done"
		}
	}
	return out
}

// watchSource is the API surface a watch needs, so tests run without a server.
type watchSource interface {
	Stream(ctx context.Context, id string, onMsg func(apiclient.DeployEventMessage) error) error
	Result(ctx context.Context, app, id string) (watchResult, error)
}

// watchResult is what the verdict block shows beyond the events.
type watchResult struct {
	App      string
	DeployID string
	Status   string
	URLs     []string
	Version  string
	Changed  string
	Started  time.Time
	Finished time.Time
	Failure  *apiclient.DeployFailure
	Error    string
}

type watchConfig struct {
	Prog        string
	Out         io.Writer
	Err         io.Writer
	TTY         bool
	JSON        bool
	Width       int
	FailTail    int
	Timeout     time.Duration
	BackoffBase time.Duration
	BackoffMax  time.Duration
	Retries     int
	Sleep       func(ctx context.Context, d time.Duration) error
}

type watchOutcome struct {
	Code   int
	Result watchResult
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// runDeployWatch follows one deploy until it ends. Cancelling parent detaches and never cancels the deploy.
func runDeployWatch(parent context.Context, cfg watchConfig, src watchSource, id string) watchOutcome {
	if cfg.Sleep == nil {
		cfg.Sleep = sleepCtx
	}
	ctx, cancel := context.WithTimeout(parent, cfg.Timeout)
	defer cancel()
	r := &watchRenderer{cfg: cfg}
	var events []apiclient.DeployEvent
	seen := map[string]bool{}
	var app, verdict string
	ended := false
	add := func(e apiclient.DeployEvent) {
		if e.ID != "" && seen[e.ID] {
			return
		}
		seen[e.ID] = true
		events = append(events, e)
	}
	failures, backoff := 0, cfg.BackoffBase
	for {
		got := false
		err := src.Stream(ctx, id, func(m apiclient.DeployEventMessage) error {
			got = true
			if m.Verdict != "" {
				verdict = m.Verdict
			}
			switch m.Type {
			case msgSnapshot:
				if m.Timeline != nil {
					app = sanitizeServerText(m.Timeline.App)
					for _, e := range m.Timeline.Events {
						add(e)
					}
				}
			case msgEvent:
				if m.Event != nil {
					add(*m.Event)
				}
			case msgEnd:
				ended = true
				return errTimelineEnd
			}
			r.step(foldWatchEvents(events, false))
			return nil
		})
		if ended || ctx.Err() != nil {
			break
		}
		if got {
			failures, backoff = 0, cfg.BackoffBase
		}
		failures++
		if failures > cfg.Retries {
			_, _ = fmt.Fprintf(cfg.Err, "lost the event stream for deploy %s: %v\n", id, err)
			return r.detach(id, app, "lost", exitNetwork)
		}
		_, _ = fmt.Fprintf(cfg.Err, "stream dropped, output is stale, retrying in %s\n", backoff)
		if cfg.Sleep(ctx, backoff) != nil {
			break
		}
		if backoff *= 2; backoff > cfg.BackoffMax {
			backoff = cfg.BackoffMax
		}
	}
	switch {
	case parent.Err() != nil:
		return r.detach(id, app, "detached", exitWatchDetached)
	case !ended:
		return r.detach(id, app, "timeout", exitDeployTimeout)
	}
	phases := foldWatchEvents(events, true)
	r.step(phases)
	res, err := src.Result(parent, app, id)
	if err != nil {
		_, _ = fmt.Fprintf(cfg.Err, "could not read the final deploy state: %v\n", err)
	}
	if res.App == "" {
		res.App = app
	}
	if res.DeployID == "" {
		res.DeployID = id
	}
	ok := verdict == "succeeded" || verdict == "watching" || (verdict == "" && res.Status == apiclient.DeployOutcomeHealthy)
	if res.Started.IsZero() && len(events) > 0 {
		res.Started, res.Finished = events[0].At, events[len(events)-1].At
	}
	r.verdict(res, phases, ok, verdict)
	if ok {
		return watchOutcome{Code: exitOK, Result: res}
	}
	return watchOutcome{Code: exitDeployNotHealthy, Result: res}
}

// watchRenderer prints phase progress. On a terminal a finished phase collapses to one line;
// elsewhere every line prints plain with a [phase] prefix and the cursor never moves.
type watchRenderer struct {
	cfg       watchConfig
	collapsed int
	header    bool
	printed   int
	region    int
}

func (r *watchRenderer) printf(format string, a ...any) { _, _ = fmt.Fprintf(r.cfg.Out, format, a...) }

func (r *watchRenderer) jsonLine(v any) {
	b, err := json.Marshal(v)
	if err == nil {
		_, _ = fmt.Fprintf(r.cfg.Out, "%s\n", b)
	}
}

func (r *watchRenderer) fit(s string) string {
	w := r.cfg.Width
	if w <= 8 {
		return s
	}
	if rs := []rune(s); len(rs) > w-4 {
		return string(rs[:w-5]) + "…"
	}
	return s
}

func (r *watchRenderer) glyph(p watchPhase) string {
	switch {
	case p.State == "failed" && r.cfg.TTY:
		return "✗"
	case p.State == "failed":
		return "FAIL"
	case r.cfg.TTY:
		return "✓"
	}
	return "ok"
}

func (r *watchRenderer) step(phases []watchPhase) {
	for r.collapsed < len(phases) && phases[r.collapsed].State != "active" {
		r.finish(phases[r.collapsed])
		r.collapsed++
		r.header, r.printed, r.region = false, 0, 0
	}
	if r.collapsed >= len(phases) {
		return
	}
	p := phases[r.collapsed]
	if !r.header {
		r.header = true
		switch {
		case r.cfg.JSON:
			r.jsonLine(map[string]any{"type": "phase", "phase": p.Code, "name": p.Name, "state": "active"})
		case r.cfg.TTY:
			r.printf("▸ %s\n", p.Name)
			r.region++
		default:
			r.printf("[%s] started\n", p.Name)
		}
	}
	for ; r.printed < len(p.Lines); r.printed++ {
		switch {
		case r.cfg.JSON:
		case r.cfg.TTY:
			r.printf("  %s\n", r.fit(p.Lines[r.printed]))
			r.region++
		default:
			r.printf("[%s] %s\n", p.Name, p.Lines[r.printed])
		}
	}
}

func (r *watchRenderer) finish(p watchPhase) {
	dur := p.duration().Round(time.Second)
	if r.cfg.JSON {
		r.jsonLine(map[string]any{"type": "phase", "phase": p.Code, "name": p.Name, "state": p.State, "duration_ms": p.duration().Milliseconds(), "lines": len(p.Lines)})
		return
	}
	count := fmt.Sprintf("%d lines", len(p.Lines))
	if len(p.Lines) == 1 {
		count = "1 line"
	}
	summary := fmt.Sprintf("%s %s %s (%s)", r.glyph(p), p.Name, dur, count)
	if !r.cfg.TTY {
		for ; r.printed < len(p.Lines); r.printed++ {
			r.printf("[%s] %s\n", p.Name, p.Lines[r.printed])
		}
		r.printf("[%s] %s %s (%s)\n", p.Name, r.glyph(p), dur, count)
		return
	}
	if r.region > 0 {
		r.printf("\x1b[%dA\r\x1b[J", r.region)
	}
	r.printf("%s\n", styleFor(r.cfg.Out).paint(phaseColor(p), summary))
	if p.State == "failed" {
		tail := p.Lines
		if n := r.cfg.FailTail; n >= 0 && len(tail) > n {
			tail = tail[len(tail)-n:]
		}
		for _, l := range tail {
			r.printf("  %s\n", r.fit(l))
		}
	}
}

func phaseColor(p watchPhase) string {
	if p.State == "failed" {
		return ansiRed
	}
	return ansiGreen
}

func shortWatchID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func (r *watchRenderer) detach(id, app, state string, code int) watchOutcome {
	if r.cfg.JSON {
		r.jsonLine(map[string]any{"type": "verdict", "state": state, "deploy_id": id, "app": app})
		return watchOutcome{Code: code}
	}
	prog := r.cfg.Prog
	switch state {
	case "timeout":
		r.printf("watch timed out, deploy %s keeps running on the server\n", shortWatchID(id))
	case "lost":
		r.printf("stopped watching, deploy %s keeps running on the server\n", shortWatchID(id))
	default:
		r.printf("detached: deploy %s keeps running on the server, Ctrl-C does not cancel it\n", shortWatchID(id))
	}
	r.printf("  re-attach: %s deploy --watch %s\n", prog, id)
	if app != "" {
		r.printf("  or:        %s logs %s --follow\n", prog, app)
	}
	return watchOutcome{Code: code}
}

func (r *watchRenderer) verdict(res watchResult, phases []watchPhase, ok bool, verdict string) {
	var failing *watchPhase
	for i := range phases {
		if phases[i].State == "failed" {
			failing = &phases[i]
			break
		}
	}
	if failing == nil && !ok && len(phases) > 0 {
		failing = &phases[len(phases)-1]
	}
	dur := res.Finished.Sub(res.Started).Round(time.Second)
	if r.cfg.JSON {
		v := map[string]any{"type": "verdict", "state": map[bool]string{true: "succeeded", false: "failed"}[ok], "verdict": verdict, "app": res.App, "deploy_id": res.DeployID, "duration_ms": dur.Milliseconds(), "urls": res.URLs}
		if failing != nil && !ok {
			v["failing_phase"] = failing.Code
		}
		if res.Failure != nil {
			v["code"] = res.Failure.Code
		}
		r.jsonLine(v)
		return
	}
	st := styleFor(r.cfg.Out)
	prog := r.cfg.Prog
	row := func(k, v string) {
		if v != "" {
			r.printf("  %-9s %s\n", k, v)
		}
	}
	if ok {
		r.printf("\n%s\n", st.paint(ansiGreen, "deploy succeeded"))
	} else {
		where := ""
		if failing != nil {
			where = " in " + failing.Name
		}
		r.printf("\n%s\n", st.paint(ansiRed, "deploy failed"+where))
	}
	row("app", res.App)
	row("deploy", shortWatchID(res.DeployID))
	row("version", res.Version)
	row("changed", res.Changed)
	row("duration", dur.String())
	for i, u := range res.URLs {
		row(map[bool]string{true: "url", false: ""}[i == 0], u)
	}
	if ok {
		return
	}
	if res.Failure != nil {
		row("code", sanitizeServerText(res.Failure.Code))
		row("cause", sanitizeServerText(res.Failure.Cause))
	} else {
		row("error", sanitizeServerText(res.Error))
	}
	if failing != nil {
		lines := append(append([]string{}, failing.Lines...), failing.Errors...)
		if n := r.cfg.FailTail; n >= 0 && len(lines) > n {
			lines = lines[len(lines)-n:]
		}
		if len(lines) > 0 {
			r.printf("  last lines:\n")
			for _, l := range lines {
				r.printf("    | %s\n", l)
			}
		}
	}
	if res.Failure != nil && isKnownErrorCode(res.Failure.Code) {
		r.printf("  next: %s explain %s\n", prog, sanitizeServerText(res.Failure.Code))
	}
	r.printf("  logs: %s logs %s\n  rollback: %s apps rollback %s\n", prog, res.App, prog, res.App)
}
