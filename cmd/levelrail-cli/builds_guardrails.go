package main

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	guardrailLevelDanger   = "danger"
	guardrailCapsMissing   = "not_enforced"
	guardrailSkipUnknown   = "size unknown"
	guardrailSkipExhausted = "no free memory for one build"
)

// guardrailChange is one global limit moved to a safe value; From 0 means it had no limit.
type guardrailChange struct {
	Field  string `json:"field"`
	From   int    `json:"from"`
	To     int    `json:"to"`
	Server string `json:"server"`
}

type guardrailSkip struct {
	Server string `json:"server"`
	Reason string `json:"reason"`
}

// guardrailFix is the one JSON document of --fix, for the preview and the saved result.
type guardrailFix struct {
	Applied       bool                   `json:"applied"`
	Changes       []guardrailChange      `json:"changes"`
	Skipped       []guardrailSkip        `json:"skipped"`
	NotEnforcedOn []string               `json:"not_enforced_on"`
	Limits        *apiclient.BuildLimits `json:"limits,omitempty"`
}

// runBuildsGuardrails implements "builds guardrails [show]" and "builds guardrails --fix [--yes]".
func runBuildsGuardrails(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0a384e6b8f38
	show := len(args) > 0 && args[0] == "show"
	if show {
		args = args[1:]
	}
	var fix, yes bool
	c, code, ok := parseBuildsCall(prog, "builds guardrails", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&fix, "fix", false, "show the safe values for the unsafe limits; changes nothing without --yes")
		fs.BoolVar(&yes, "yes", false, "with --fix, save the safe values (root only)")
	})
	if !ok {
		return code
	}
	if len(c.rest) != 0 {
		return reportError(stdout, stderr, c.jsonO, newValidationError("builds guardrails takes no arguments besides show"))
	}
	if show && fix {
		return reportError(stdout, stderr, c.jsonO, newValidationError("use either show or --fix, not both"))
	}
	if yes && !fix {
		return reportError(stdout, stderr, c.jsonO, newValidationError("--yes only works together with --fix"))
	}
	g, err := c.client.GetBuildGuardrails(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds guardrails: %w", err))
	}
	if !fix {
		return writeScheduledTaskResult(stdout, stderr, c.of, g, func() { printBuildGuardrails(stdout, g) })
	}
	plan := planGuardrailFix(g.Nodes)
	if yes && len(plan.Changes) > 0 {
		limits, err := c.client.SetBuildLimits(bg(), guardrailRequest(plan.Changes))
		if err != nil {
			return reportError(stdout, stderr, c.jsonO, fmt.Errorf("builds guardrails: save safe limits: %w", err))
		}
		plan.Applied, plan.Limits = true, &limits
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, plan, func() { printGuardrailFix(stdout, plan) })
}

// planGuardrailFix takes the lowest safe value per unsafe limit, because the limits are global.
func planGuardrailFix(nodes []apiclient.BuildGuardrailNode) guardrailFix {
	plan := guardrailFix{Changes: []guardrailChange{}, Skipped: []guardrailSkip{}, NotEnforcedOn: []string{}}
	var usable []apiclient.BuildGuardrailNode
	for _, n := range nodes {
		if n.Enforcement == guardrailCapsMissing {
			plan.NotEnforcedOn = append(plan.NotEnforcedOn, n.Name)
		}
		switch {
		case !n.Known:
			plan.Skipped = append(plan.Skipped, guardrailSkip{Server: n.Name, Reason: guardrailSkipUnknown})
		case n.Envelope.Exhausted:
			plan.Skipped = append(plan.Skipped, guardrailSkip{Server: n.Name, Reason: guardrailSkipExhausted})
		default:
			usable = append(usable, n)
		}
	}
	for _, f := range []struct {
		name string
		now  func(apiclient.BuildGuardrailEffective) int
		safe func(apiclient.BuildGuardrailEnvelope) int
	}{
		{"max_concurrent", func(e apiclient.BuildGuardrailEffective) int { return e.MaxConcurrent }, func(e apiclient.BuildGuardrailEnvelope) int { return e.MaxConcurrent }},
		{"memory_mb", func(e apiclient.BuildGuardrailEffective) int { return e.MemoryMB }, func(e apiclient.BuildGuardrailEnvelope) int { return e.MemoryMB }},
		{"cpu_millis", func(e apiclient.BuildGuardrailEffective) int { return e.CPUMillis }, func(e apiclient.BuildGuardrailEnvelope) int { return e.CPUMillis }},
		{"timeout_seconds", func(e apiclient.BuildGuardrailEffective) int { return e.TimeoutSeconds }, func(e apiclient.BuildGuardrailEnvelope) int { return e.TimeoutSeconds }},
	} {
		ch := guardrailChange{Field: f.name}
		unsafe := false
		for _, n := range usable {
			if guardrailUnsafe(n, f.name) {
				unsafe, ch.From = true, f.now(n.Effective)
			}
			// A safe value of 0 would be saved as unlimited.
			if v := f.safe(n.Envelope); v > 0 && (ch.To == 0 || v < ch.To) {
				ch.To, ch.Server = v, n.Name
			}
		}
		// Never raise a limit: lowering another field already resolves this one.
		if unsafe && ch.To > 0 && (ch.From <= 0 || ch.To < ch.From) {
			plan.Changes = append(plan.Changes, ch)
		}
	}
	return plan
}

func guardrailUnsafe(n apiclient.BuildGuardrailNode, field string) bool {
	for _, f := range n.Findings {
		if f.Field == field && f.Level == guardrailLevelDanger {
			return true
		}
	}
	return false
}

func guardrailRequest(changes []guardrailChange) apiclient.BuildLimitsRequest {
	var req apiclient.BuildLimitsRequest
	for _, ch := range changes {
		to := ch.To
		switch ch.Field {
		case "max_concurrent":
			req.MaxConcurrent = &to
		case "memory_mb":
			req.MemoryMB = &to
		case "cpu_millis":
			req.CPUMillis = &to
		case "timeout_seconds":
			req.TimeoutSeconds = &to
		}
	}
	return req
}

func guardrailValue(field string, n int) string {
	switch field {
	case "memory_mb":
		return limitText(n, " MiB")
	case "cpu_millis":
		return limitText(n, "m")
	case "timeout_seconds":
		return secondsText(n)
	default:
		return limitText(n, "")
	}
}

func printGuardrailFix(w io.Writer, plan guardrailFix) {
	if len(plan.Changes) == 0 {
		_, _ = fmt.Fprintln(w, "no limit to change")
	} else {
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "limit\tnow\tnew\tset by server")
		for _, ch := range plan.Changes {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", ch.Field, guardrailValue(ch.Field, ch.From), guardrailValue(ch.Field, ch.To), sanitizeServerText(ch.Server))
		}
		_ = tw.Flush()
	}
	for _, s := range plan.Skipped {
		_, _ = fmt.Fprintf(w, "not counted: %s (%s)\n", sanitizeServerText(s.Server), s.Reason)
	}
	if len(plan.NotEnforcedOn) > 0 {
		_, _ = fmt.Fprintf(w, "warning: CPU and memory caps are not applied on %s\n", sanitizeServerText(strings.Join(plan.NotEnforcedOn, ", ")))
	}
	switch {
	case len(plan.Changes) == 0:
	case plan.Applied:
		_, _ = fmt.Fprintln(w, "saved for builds that start from now on; apps with their own build limits keep them")
	default:
		_, _ = fmt.Fprintln(w, "preview only, nothing was saved; add --yes to save. Apps with their own build limits keep them")
	}
}

func limitText(n int, unit string) string {
	if n <= 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d%s", n, unit)
}

func secondsText(n int) string {
	if n <= 0 {
		return "unlimited"
	}
	return (time.Duration(n) * time.Second).String()
}

func printBuildGuardrails(w io.Writer, g apiclient.BuildGuardrails) {
	_, _ = fmt.Fprintf(w, "overall: %s\n", g.Level)
	for _, n := range g.Nodes {
		_, _ = fmt.Fprintf(w, "\n%s: %s, %s server, caps %s\n", sanitizeServerText(n.Name), n.Level, n.Tier, n.Enforcement)
		if n.Known {
			_, _ = fmt.Fprintf(w, "capacity: %d CPUs, %d MiB, %d MiB for apps, %d MiB free for builds\n",
				n.Capacity.CPUs, n.Capacity.RAMMB, n.Capacity.AppsMB, n.Capacity.PoolMB)
		} else {
			_, _ = fmt.Fprintln(w, "capacity: unknown")
		}
		if n.Envelope.Exhausted {
			_, _ = fmt.Fprintln(w, "warning:  not enough free memory for one build; free memory or build on another server")
		}
		tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
		e, s := n.Effective, n.Envelope
		_, _ = fmt.Fprintln(tw, "limit\tin effect\tsafe default")
		_, _ = fmt.Fprintf(tw, "builds at once\t%s\t%s\n", limitText(e.MaxConcurrent, ""), limitText(s.MaxConcurrent, ""))
		_, _ = fmt.Fprintf(tw, "memory per build\t%s\t%s\n", limitText(e.MemoryMB, " MiB"), knownText(n.Known, limitText(s.MemoryMB, " MiB")))
		_, _ = fmt.Fprintf(tw, "cpu per build\t%s\t%s\n", limitText(e.CPUMillis, "m"), knownText(n.Known, limitText(s.CPUMillis, "m")))
		_, _ = fmt.Fprintf(tw, "timeout\t%s\t%s\n", secondsText(e.TimeoutSeconds), secondsText(s.TimeoutSeconds))
		_ = tw.Flush()
		for _, f := range n.Findings {
			_, _ = fmt.Fprintf(w, "%s %s: %s\n", f.Level, f.Field, sanitizeServerText(f.Message))
		}
	}
	if len(planGuardrailFix(g.Nodes).Changes) > 0 {
		_, _ = fmt.Fprintln(w, "\nsome limits are unsafe; add --fix to see safe values")
	}
}

func knownText(known bool, v string) string {
	if !known {
		return "unknown"
	}
	return v
}
