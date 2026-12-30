package diagnose

import (
	"slices"
	"strings"
	"time"
)

// ApplyHostFacts applies the facts the decider contract does not carry, so a forced stop
// is not read as an out of memory kill and kernel or provider trouble is not lost.
func ApplyHostFacts(res Result, in Input) Result {
	// ref: c04e4c6a6825
	causes := slices.Clone(res.Causes)
	var removed []Cause
	var added bool
	has := func(code string) bool {
		return slices.ContainsFunc(causes, func(c Cause) bool { return c.Code == code })
	}
	if stop := ruleForcedStop(in, nil); stop != nil {
		causes = slices.DeleteFunc(causes, func(c Cause) bool {
			// A log line that says out of memory still stands on its own.
			drop := c.Code == CauseOOMKilled && !slices.ContainsFunc(c.Evidence, func(s Signal) bool { return s.Source != "container_state" })
			if drop {
				removed = append(removed, c)
			}
			return drop
		})
		if !has(CauseForcedStop) {
			causes, added = append(causes, *stop), true
		}
	}
	for _, c := range hostCauses(in) {
		if !has(c.Code) {
			causes, added = append(causes, c), true
		}
	}
	old, updated := nameRealDatabaseHosts(causes, in.Facts.Databases)
	oldFix, newFix := applyVerifiedOrigin(causes, in)
	if newFix != "" && res.Suggestion == oldFix {
		res.Suggestion = newFix
	}
	if !added && len(removed) == 0 && updated == "" && newFix == "" {
		return res
	}
	if updated != "" && res.Explanation == old {
		res.Explanation = updated
	}
	res.Causes = orderCauses(causes)
	return settle(res, removed)
}

// settle moves the headline and signals off causes that were taken out of res.
func settle(res Result, removed []Cause) Result {
	stale := res.Confidence == ConfidenceNone
	for _, gone := range removed {
		stale = stale || res.Explanation == gone.Explanation
		res.MatchedSignals = slices.DeleteFunc(slices.Clone(res.MatchedSignals), func(s Signal) bool {
			return slices.ContainsFunc(gone.Evidence, func(e Signal) bool { return e.Source == s.Source && e.Excerpt == s.Excerpt })
		})
	}
	if !stale {
		return res
	}
	if len(res.Causes) == 0 {
		if len(removed) > 0 {
			none := fallback(Input{})
			res.Explanation, res.Suggestion, res.Confidence = none.Explanation, none.Suggestion, none.Confidence
		}
		return res
	}
	top := res.Causes[0]
	res.Explanation, res.Confidence, res.Suggestion = top.Explanation, top.Confidence, ""
	if len(top.Fixes) > 0 {
		res.Suggestion = top.Fixes[0].Label
	}
	res.MatchedSignals = append(res.MatchedSignals, top.Evidence...)
	return res
}

// Annotate drops causes nothing backs, stamps each fact with its time and lists
// what each remaining cause could not check.
func Annotate(res Result, in Input, scrub func(string) string) Result {
	var causes, removed []Cause
	for _, c := range res.Causes {
		if len(c.Evidence) == 0 {
			removed = append(removed, c)
			continue
		}
		c.Evidence = stamped(c.Evidence, in, scrub)
		c.Missing = missingFor(c, in)
		causes = append(causes, c)
	}
	res.Causes = causes
	if len(removed) > 0 {
		res.Causes = orderCauses(causes)
		res = settle(res, removed)
	}
	res.MatchedSignals = stamped(res.MatchedSignals, in, scrub)
	return res
}

func stamped(signals []Signal, in Input, scrub func(string) string) []Signal {
	out := slices.Clone(signals)
	for i := range out {
		out[i].At = signalTime(out[i], in, scrub)
	}
	return out
}

// signalTime is when the fact happened or was read, zero when the source did not record it.
func signalTime(s Signal, in Input, scrub func(string) string) time.Time {
	switch s.Source {
	case "logs":
		return logTime(in, s.Excerpt, scrub)
	case "deploy_attempt.error":
		if in.Attempt != nil {
			return in.Attempt.At
		}
	case "container_state", "kernel_log":
		return in.Facts.ExitedAt
	case "container_sockets", "image", "crashloop_rule", "provider_status":
		return in.CollectedAt
	}
	if name, ok := strings.CutPrefix(s.Source, "condition:"); ok {
		for _, c := range in.Conditions {
			if name == c.Type || name == c.Type+"."+c.Reason {
				return c.At
			}
		}
	}
	return time.Time{}
}

// logTime finds the quoted line again; the decider may have been given the scrubbed form.
func logTime(in Input, excerpt string, scrub func(string) string) time.Time {
	if len(in.LogTimes) != len(in.RecentLogLines) {
		return time.Time{}
	}
	for i, entry := range in.RecentLogLines {
		for _, l := range strings.Split(entry, "\n") {
			if truncate(strings.TrimSpace(l)) == excerpt || truncate(strings.TrimSpace(scrub(l))) == excerpt {
				return in.LogTimes[i]
			}
		}
	}
	return time.Time{}
}

func missingFor(c Cause, in Input) []string {
	f := in.Facts
	logged := slices.ContainsFunc(c.Evidence, func(s Signal) bool { return s.Source == "logs" })
	var out []string
	switch c.Code {
	case CauseOOMKilled:
		if !f.OOMKilled {
			out = append(out, "the container state does not record an out of memory kill")
		}
		if f.MemoryBytes <= 0 {
			out = append(out, "no memory limit is configured to compare against")
		}
	case CauseWrongPort, CauseHealthcheckFail, CauseLoopbackOnly:
		if len(f.ListeningPorts) == 0 {
			out = append(out, "the ports the container listens on were not read")
		}
	case CauseCrashloopGeneric:
		if !logged {
			out = append(out, "no log line explains the exit")
		}
		if !f.HasExit {
			out = append(out, "the exit code was not read")
		}
	}
	if len(in.RecentLogLines) == 0 {
		out = append(out, "no recent log lines were available")
	}
	if slices.ContainsFunc(c.Evidence, func(s Signal) bool { return s.At.IsZero() }) {
		out = append(out, "the time of some evidence was not recorded")
	}
	return out
}
