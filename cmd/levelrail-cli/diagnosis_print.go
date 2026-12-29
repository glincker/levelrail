package main

import (
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/diagnose"
)

// printDiagnosisCauses prints each typed cause with its numbered fixes, the
// numbers "apps diagnose --apply-fix" takes.
func printDiagnosisCauses(out io.Writer, d diagnosisResource) {
	if len(d.Causes) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\ncauses:")
	for _, c := range d.Causes {
		_, _ = fmt.Fprintf(out, "  %s (%s): %s\n", c.Code, c.Confidence, c.Title)
		for _, e := range c.Evidence {
			_, _ = fmt.Fprintf(out, "    fact [%s, %s]: %s\n", e.Source, factTime(e.At), e.Excerpt)
		}
		for _, m := range c.Missing {
			_, _ = fmt.Fprintf(out, "    missing: %s\n", m)
		}
		for _, f := range c.Fixes {
			_, _ = fmt.Fprintf(out, "    fix %d [%s]: %s\n", f.N, f.Kind, f.Label)
			for _, ch := range f.Changes {
				if strings.HasPrefix(ch.Field, diagnose.ConnectionFieldPrefix) {
					continue
				}
				if ch.NeedsInput {
					_, _ = fmt.Fprintf(out, "      %s: needs a value (--input %s=VALUE)\n", ch.Field, ch.Field)
					continue
				}
				_, _ = fmt.Fprintf(out, "      %s: %s -> %s\n", ch.Field, ch.From, ch.To)
			}
			if f.Hint != "" {
				_, _ = fmt.Fprintf(out, "      %s\n", f.Hint)
			}
		}
	}
}

func factTime(at *time.Time) string {
	if at == nil {
		return "time unknown"
	}
	return at.Local().Format(time.DateTime)
}

// printConnectCommands prints the command for each "connect a database" fix.
// current holds the app's literal env, so an overridden value is named first.
func printConnectCommands(out io.Writer, prog, app string, d diagnosisResource, current map[string]string) {
	seen := map[string]bool{}
	for _, env := range connectEnvNames(d) {
		if seen[env] {
			continue
		}
		seen[env] = true
		if len(seen) == 1 {
			_, _ = fmt.Fprintf(out, "\nconnect a database (list them: %s apps connections suggest %s):\n", prog, app)
		}
		if old := current[env]; old != "" {
			_, _ = fmt.Fprintf(out, "  this overrides the value now set for %s: %s\n", env, maskedValue(old))
		}
		_, _ = fmt.Fprintf(out, "  %s apps connect %s <database> --env-var %s\n", prog, app, env)
	}
}

func connectEnvNames(d diagnosisResource) []string {
	var out []string
	for _, c := range d.Causes {
		for _, f := range c.Fixes {
			for _, ch := range f.Changes {
				if env, ok := strings.CutPrefix(ch.Field, diagnose.ConnectionFieldPrefix); ok {
					out = append(out, env)
				}
			}
		}
	}
	return out
}

// maskedValue shows only the scheme and host of a URL: a path can carry a token too.
func maskedValue(v string) string {
	u, err := url.Parse(v)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "(hidden)"
	}
	return u.Scheme + "://" + u.Host
}

// printRecentChanges prints the "what changed" section: newest first, the
// likely cause tagged.
func printRecentChanges(out io.Writer, r *apiclient.RecentChangesResource, indent string) {
	if r == nil {
		return
	}
	window := (time.Duration(r.WindowSeconds) * time.Second).String()
	if len(r.Changes) == 0 {
		_, _ = fmt.Fprintf(out, "%sno changes in the last %s\n", indent, window)
		return
	}
	_, _ = fmt.Fprintf(out, "%schanged in the last %s:\n", indent, window)
	for _, c := range r.Changes {
		line := c.At.Local().Format("15:04:05") + " " + c.Title
		if len(c.Keys) > 0 {
			line += " [" + strings.Join(c.Keys, ", ") + "]"
		}
		if c.Detail != "" {
			line += " (" + c.Detail + ")"
		}
		if c.Actor != "" {
			line += " by " + c.Actor
		}
		if c.LikelyCause {
			line += "  <- likely cause"
		}
		_, _ = fmt.Fprintf(out, "%s  %s\n", indent, line)
	}
	if more := r.Total - len(r.Changes); more > 0 {
		_, _ = fmt.Fprintf(out, "%s  and %d more\n", indent, more)
	}
}
