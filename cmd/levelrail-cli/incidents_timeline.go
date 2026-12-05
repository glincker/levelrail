package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func printIncidentTimeline(w io.Writer, t apiclient.IncidentChangeTimeline) {
	// ref: b48823235c5b
	_, _ = fmt.Fprintf(w, "%s: %s to %s (impact at %s)\n%s\n", t.IncidentID, t.Since.Format(time.RFC3339), t.Until.Format(time.RFC3339), t.ImpactAt.Format(time.RFC3339), t.Note)
	if len(t.Entries) == 0 {
		_, _ = fmt.Fprintln(w, "No changes you can read in this window.")
	}
	phase := ""
	for _, e := range t.Entries {
		if e.Phase != phase {
			phase = e.Phase
			heading := t.Label
			if phase != "before_impact" {
				heading = "during the incident"
			}
			_, _ = fmt.Fprintf(w, "\n%s\n", heading)
		}
		_, _ = fmt.Fprintf(w, "%s  %-7s %-20s %s\n", e.At.Format(time.RFC3339), e.Kind, e.App, strings.TrimSpace(e.Summary+" "+e.Status))
	}
	if t.Truncated {
		_, _ = fmt.Fprintf(w, "\nTruncated: more rows exist for %s.\n", strings.Join(t.TruncatedSources, ", "))
	}
	if !t.AuditIncluded {
		_, _ = fmt.Fprintln(w, "\nAudit entries are not included: reading them needs root.")
	}
}
