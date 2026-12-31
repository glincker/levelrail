package diagnose

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// HealthPathCandidates are the readiness paths tried, in order, when a probe
// gets a 404 from the configured one.
var HealthPathCandidates = []string{"/healthz", "/health", "/", "/api/health", "/up", "/status", "/ping"}

const maxHealthFixes = 3

var listenLogRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:listening|listen|serving|running|started|ready)\b[^\n]{0,40}\b(?:on|at)\b[^\n]{0,30}?(?:port\s*|:)(\d{2,5})\b`),
	regexp.MustCompile(`(?i)Local:\s+https?://[^:\s]+:(\d{2,5})`),
	regexp.MustCompile(`(?i)Uvicorn running on https?://[^:\s]+:(\d{2,5})`),
	regexp.MustCompile(`(?i)Listening at: https?://[^:\s]+:(\d{2,5})`),
	regexp.MustCompile(`(?i)port\s*[:=]?\s*(\d{2,5})\b[^\n]{0,20}(?:listening|started|ready)`),
}

// confirmedMismatchRe matches the reconciler's own readiness verdict. A list of
// several ports does not match, so an ambiguous one is never picked.
var confirmedMismatchRe = regexp.MustCompile(`the app listens on port (\d{1,5}) but the configured port is (\d{1,5})\b`)

// confirmedMismatch is the port the platform saw inside the failed container,
// which is stopped by now. It is dropped once the configured port has changed.
func confirmedMismatch(port int, lines []line) (line, int, bool) {
	for _, l := range lines {
		if l.source == "logs" {
			continue
		}
		m := confirmedMismatchRe.FindStringSubmatch(l.text)
		if m == nil || m[2] != strconv.Itoa(port) {
			continue
		}
		if p, err := strconv.Atoi(m[1]); err == nil && p > 0 {
			return l, p, true
		}
	}
	return line{}, 0, false
}

var healthNeedles = []string{"readiness probe", "timed out waiting for", "connection refused", "unhealthy", "health check failed", "healthcheck"}

// healthFailing skips lines about an unreachable database: they are not the readiness probe.
func healthFailing(in Input, lines []line) (line, bool) {
	for _, l := range lines {
		if _, dependency := parseDependency(in, l); dependency {
			continue
		}
		if hl, ok := firstContains([]line{l}, healthNeedles...); ok {
			return hl, true
		}
	}
	return line{}, false
}

func ruleWrongPort(in Input, lines []line) *Cause {
	f := in.Facts
	if f.Port <= 0 {
		return nil
	}
	var actual int
	var ev []Signal
	conf := ConfidenceMedium
	seenLine, seen, confirmed := confirmedMismatch(f.Port, lines)
	switch {
	case len(f.ListeningPorts) > 0:
		if containsInt(f.ListeningPorts, f.Port) {
			return nil
		}
		actual = f.ListeningPorts[0]
		conf = ConfidenceHigh
		ev = append(ev, Signal{Source: "container_sockets", Excerpt: fmt.Sprintf("listening on %v, configured port is %d", f.ListeningPorts, f.Port)})
	case confirmed:
		actual = seen
		conf = ConfidenceHigh
		ev = append(ev, evidence(seenLine))
	default:
		hl, failing := healthFailing(in, lines)
		if !failing {
			return nil
		}
		if l, m, ok := firstMatchAny(lines, listenLogRes); ok {
			if p, err := strconv.Atoi(m[1]); err == nil && p != f.Port {
				actual = p
				ev = append(ev, evidence(l), evidence(hl))
			}
		}
		if actual == 0 && len(f.ExposedPorts) > 0 && !containsInt(f.ExposedPorts, f.Port) {
			actual = f.ExposedPorts[0]
			ev = append(ev, Signal{Source: "image", Excerpt: fmt.Sprintf("image exposes %v, configured port is %d", f.ExposedPorts, f.Port)}, evidence(hl))
		}
	}
	if actual == 0 || actual == f.Port {
		return nil
	}
	return &Cause{
		Code:        CauseWrongPort,
		Title:       "App listens on a different port than configured",
		Explanation: fmt.Sprintf("The app is configured for port %d but appears to listen on %d, so traffic and health checks never reach it.", f.Port, actual),
		Confidence:  conf,
		Evidence:    ev,
		Fixes: []Fix{{
			Label:    fmt.Sprintf("Change the app port from %d to %d", f.Port, actual),
			Kind:     FixPatch,
			Changes:  []Change{{Field: "port", From: strconv.Itoa(f.Port), To: strconv.Itoa(actual)}},
			Redeploy: true,
		}},
	}
}

var (
	status404Re  = regexp.MustCompile(`(?i)(?:status|returned|got|http|code)\D{0,12}404|404 not found`)
	refusedNeedl = "connection refused"
)

func ruleHealthcheck(in Input, lines []line) *Cause {
	hl, ok := healthFailing(in, lines)
	if !ok {
		return nil
	}
	if ruleWrongPort(in, lines) != nil || ruleLoopbackOnly(in, lines) != nil {
		return nil
	}
	// A process that already exited is a crash, not a slow or misrouted health check.
	if _, crashed := crashLine(lines); crashed {
		return nil
	}
	if _, down := notStayingUp(in, lines); down {
		return nil
	}
	c := &Cause{
		Code:       CauseHealthcheckFail,
		Title:      "Readiness check never passed",
		Confidence: ConfidenceMedium,
		Evidence:   []Signal{evidence(hl)},
	}
	if l, found := firstMatchLine(lines, status404Re); found {
		c.Evidence = append(c.Evidence, evidence(l))
		c.Confidence = ConfidenceHigh
		c.Explanation = "The readiness probe reached the app but the configured path returned 404."
		for _, p := range candidatePaths(in.Facts.HealthPath) {
			c.Fixes = append(c.Fixes, Fix{
				Label:    "Use " + p + " as the readiness path",
				Kind:     FixPatch,
				Changes:  []Change{{Field: "health.readiness.path", From: in.Facts.HealthPath, To: p}},
				Redeploy: true,
			})
		}
		return c
	}
	if strings.Contains(strings.ToLower(hl.text), refusedNeedl) {
		c.Explanation = "The readiness probe could not connect: nothing accepted the connection on the app's port."
		c.Fixes = []Fix{{Label: "Make the app listen on all interfaces on its configured port", Kind: FixManual, Hint: "Bind to 0.0.0.0 (not 127.0.0.1) on the configured port, and check the app is not crashing at startup."}}
		return c
	}
	c.Explanation = "The new container started but did not pass its readiness check in time."
	c.Fixes = []Fix{{Label: "Check the health path and startup time", Kind: FixManual, Hint: "Confirm health.readiness.path answers 200 quickly, and raise the readiness timeout if the app needs longer to start."}}
	return c
}

var loopbackListenRe = regexp.MustCompile(`(?i)(?:listening|running|serving|started|ready)\b[^\n]{0,40}\b(?:on|at)\b[^\n]{0,20}?127\.0\.0\.1:(\d{2,5})\b`)

// ruleLoopbackOnly reports a server only reachable from inside its own container.
func ruleLoopbackOnly(in Input, lines []line) *Cause {
	hl, failing := healthFailing(in, lines)
	if !failing {
		return nil
	}
	// Some servers bound to every address also print a 127.0.0.1 URL.
	if _, all := firstContains(lines, "0.0.0.0", "all addresses"); all {
		return nil
	}
	l, m, ok := firstMatch(lines, loopbackListenRe)
	if !ok || (in.Facts.Port > 0 && m[1] != strconv.Itoa(in.Facts.Port)) {
		return nil
	}
	hint := "Start the server on 0.0.0.0 instead of 127.0.0.1 (for example with a --host 0.0.0.0 flag in the start command), then redeploy."
	fix := Fix{Label: "Make the server listen on 0.0.0.0", Kind: FixManual, Hint: hint}
	if !containsFold(in.Facts.EnvKeys, "HOST") {
		fix = Fix{
			Label:    "Set HOST to 0.0.0.0 and redeploy",
			Kind:     FixPatch,
			Changes:  []Change{{Field: "env.HOST", To: "0.0.0.0"}},
			Hint:     "If the server ignores HOST: " + hint,
			Redeploy: true,
		}
	}
	return &Cause{
		Code:        CauseLoopbackOnly,
		Title:       "App only listens on localhost",
		Explanation: "The server is bound to 127.0.0.1, which only accepts connections from inside its own container, so health checks and visitors cannot reach it.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l), evidence(hl)},
		Fixes:       []Fix{fix},
	}
}

func containsFold(keys []string, key string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, key) })
}

var crashNeedles = []string{"cannot find module", "modulenotfounderror", "uncaught exception", "traceback (most recent call last)", "panic:", "segmentation fault", "process exited", "exited with code", "node:internal"}

func crashLine(lines []line) (line, bool) { return firstContains(lines, crashNeedles...) }

// notStayingUp returns the signal that the container exits instead of staying up.
func notStayingUp(in Input, lines []line) (line, bool) {
	for _, c := range in.Conditions {
		if c.Status != "True" && slices.Contains(exitReasons, c.Reason) {
			return line{"condition:" + c.Type + "." + c.Reason, cmp.Or(c.Message, c.Reason)}, true
		}
	}
	// Docker drops port bindings when a container stops.
	return firstContains(lines, "has no published tcp port")
}

// Literals keep diagnose off deploysafety; a test pins them to its constants.
var exitReasons = []string{"CrashLoopBackOff", "ExitedDuringReadiness", "ExitedDuringStableWindow"}

// ruleProcessCrashed reports a process that died at start, quoting the crash line.
func ruleProcessCrashed(in Input, lines []line) *Cause {
	l, ok := crashLine(lines)
	if !ok {
		return nil
	}
	_, failing := firstContains(lines, healthNeedles...)
	exited := in.Facts.HasExit && in.Facts.ExitCode != 0
	looping := in.Crashloop != nil && in.Crashloop.Firing
	if !failing && !exited && !looping {
		return nil
	}
	// With no exit on record, a port mismatch explains the failing probe better than a crash line.
	if _, down := notStayingUp(in, lines); !down && !exited && !looping && ruleWrongPort(in, lines) != nil {
		return nil
	}
	ev := []Signal{evidence(l)}
	if in.Facts.HasExit && in.Facts.ExitCode != 0 {
		ev = append(ev, Signal{Source: "container_state", Excerpt: "exit code " + strconv.Itoa(in.Facts.ExitCode)})
	}
	return &Cause{
		Code:        CauseCrashloopGeneric,
		Title:       "App crashed on start",
		Explanation: "The process exited right after starting, so there was nothing left to answer the health check.",
		Confidence:  ConfidenceHigh,
		Evidence:    ev,
		Fixes:       []Fix{{Label: "Fix the startup error shown in the evidence", Kind: FixManual, Hint: "Read the crash line and the lines around it in the logs: a missing module, bad config or wrong entrypoint is the usual cause."}},
	}
}

func firstMatchLine(lines []line, re *regexp.Regexp) (line, bool) {
	l, _, ok := firstMatch(lines, re)
	return l, ok
}

func candidatePaths(current string) []string {
	var out []string
	for _, p := range HealthPathCandidates {
		if p == current {
			continue
		}
		out = append(out, p)
		if len(out) == maxHealthFixes {
			break
		}
	}
	return out
}

// crashTailLines is how many of the last log lines a generic crash cause quotes.
const crashTailLines = 20

func crashloopCause(in Input, lines []line) *Cause {
	cl := in.Crashloop
	firing := cl != nil && cl.Firing
	exitFail := in.Facts.HasExit && in.Facts.ExitCode != 0
	down, isDown := notStayingUp(in, lines)
	if !firing && !exitFail && !isDown {
		return nil
	}
	var ev []Signal
	if firing {
		ev = append(ev, Signal{Source: "crashloop_rule", Excerpt: crashloopExcerpt(*cl)})
	}
	if exitFail {
		ev = append(ev, Signal{Source: "container_state", Excerpt: "exit code " + strconv.Itoa(in.Facts.ExitCode)})
	}
	if isDown {
		ev = append(ev, evidence(down))
	}
	ev = append(ev, logTailEvidence(lines, crashTailLines)...)
	return &Cause{
		Code:        CauseCrashloopGeneric,
		Title:       "App keeps crashing on start",
		Explanation: "The container exits shortly after starting and no more specific cause matched.",
		Confidence:  ConfidenceMedium,
		Evidence:    ev,
		Fixes:       []Fix{{Label: "Read the last log lines before each exit", Kind: FixManual, Hint: "Look at the logs right after startup: bad config, a missing dependency service or a wrong entrypoint are the usual causes."}},
	}
}

// logTailEvidence quotes the last n non-empty log lines so a failed start shows its own output.
func logTailEvidence(lines []line, n int) []Signal {
	var tail []Signal
	for i := len(lines) - 1; i >= 0 && len(tail) < n; i-- {
		if strings.TrimSpace(lines[i].text) == "" {
			continue
		}
		tail = append(tail, evidence(lines[i]))
	}
	for i, j := 0, len(tail)-1; i < j; i, j = i+1, j-1 {
		tail[i], tail[j] = tail[j], tail[i]
	}
	return tail
}
