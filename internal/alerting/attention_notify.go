package alerting

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// summaryTitles bounds the titles named in one collapsed message.
const summaryTitles = 10

// AttentionItemNow is one warning as the latest sample saw it.
type AttentionItemNow struct {
	Key, Kind, Resource, Severity, Title, Detail, Link, App string
	ReadVisible, Silenced                                   bool
	SilencedBy                                              string
}

// ReconcileAttention moves episodes to match the sample and returns every episode that changed.
// A partial sample opens and updates but never clears: an unread source is not a resolved one.
func ReconcileAttention(known []store.AttentionEpisode, sample []AttentionItemNow, partial bool, hold time.Duration, now time.Time) ([]store.AttentionEpisode, error) {
	// ref: 01ae32a84de5
	open := map[string]store.AttentionEpisode{}
	for _, e := range known {
		if e.ClearedAt.IsZero() {
			open[e.Key] = e
		}
	}
	var changed []store.AttentionEpisode
	seen := map[string]bool{}
	for _, it := range sample {
		if seen[it.Key] {
			continue
		}
		seen[it.Key] = true
		e, ok := open[it.Key]
		if !ok {
			id, err := store.NewAttentionEpisodeID()
			if err != nil {
				return nil, err
			}
			e = store.AttentionEpisode{ID: id, Key: it.Key, Kind: it.Kind, Resource: it.Resource, OpenedAt: now}
		}
		before := e
		e.Severity, e.Title, e.Detail, e.Link, e.App = it.Severity, it.Title, it.Detail, it.Link, it.App
		e.Silenced, e.ReadVisible, e.MissingSince = it.Silenced, it.ReadVisible, time.Time{}
		if it.Silenced {
			e.SilencedBy = it.SilencedBy
		}
		if !ok || e != before {
			changed = append(changed, e)
		}
	}
	if partial {
		return changed, nil
	}
	for key, e := range open {
		if seen[key] {
			continue
		}
		if e.MissingSince.IsZero() {
			e.MissingSince = now
		}
		if now.Sub(e.MissingSince) >= hold {
			e.ClearedAt, e.Attempts, e.NextAttemptAt, e.SendError = now, 0, time.Time{}, ""
		} else if !open[key].MissingSince.IsZero() {
			continue
		}
		changed = append(changed, e)
	}
	return changed, nil
}

// AttentionMessage is one message owed: a single episode or a summary of several.
type AttentionMessage struct {
	Episodes []store.AttentionEpisode
}

// Resolved reports whether a single episode message announces the clear.
func (m AttentionMessage) Resolved() bool {
	return len(m.Episodes) == 1 && !m.Episodes[0].ClearedAt.IsZero()
}

// PlanAttentionMessages picks what to send now. budget is what is left of the hourly cap;
// when more is owed than fits, the last message folds the rest into a summary.
func PlanAttentionMessages(live []store.AttentionEpisode, floor string, budget int, now time.Time) []AttentionMessage {
	if budget <= 0 {
		return nil
	}
	var due []store.AttentionEpisode
	for _, e := range live {
		if e.Silenced || now.Before(e.NextAttemptAt) {
			continue
		}
		if e.ClearedAt.IsZero() {
			if !e.NotifiedAt.IsZero() || !e.MissingSince.IsZero() || severityRank(e.Severity) < severityRank(floor) {
				continue
			}
		} else if e.NotifiedAt.IsZero() || !e.ResolvedNotifiedAt.IsZero() {
			continue
		}
		due = append(due, e)
	}
	slices.SortStableFunc(due, func(a, b store.AttentionEpisode) int {
		if a.ClearedAt.IsZero() != b.ClearedAt.IsZero() {
			if a.ClearedAt.IsZero() {
				return -1
			}
			return 1
		}
		if d := severityRank(b.Severity) - severityRank(a.Severity); d != 0 {
			return d
		}
		return a.OpenedAt.Compare(b.OpenedAt)
	})
	singles := len(due)
	if singles > budget {
		singles = budget - 1
	}
	out := make([]AttentionMessage, 0, singles+1)
	for _, e := range due[:singles] {
		out = append(out, AttentionMessage{Episodes: []store.AttentionEpisode{e}})
	}
	if rest := due[singles:]; len(rest) > 0 {
		out = append(out, AttentionMessage{Episodes: rest})
	}
	return out
}

// attentionNoDetail lists kinds whose detail can quote application output.
var attentionNoDetail = []string{"errors_after_deploy", "errors_shared_cause", "errors_returned"}

// AttentionDetail is the cause line safe to leave the server: masked, without URLs or log text.
func AttentionDetail(kind, detail string) string {
	if slices.Contains(attentionNoDetail, kind) {
		return ""
	}
	return RedactDeliveryError(detail)
}

// AttentionURL links the item in the dashboard. It only opens a page: signing in and
// the normal permission checks still apply, and nothing runs from the link.
func AttentionURL(base, path string) string {
	if base == "" {
		return path
	}
	return strings.TrimRight(base, "/") + path
}

// Text renders the message body; base is the dashboard address, possibly empty.
func (m AttentionMessage) Text(base, itemPath string) string {
	if len(m.Episodes) > 1 {
		lines := []string{fmt.Sprintf("Server warnings: %d updates", len(m.Episodes))}
		for i, e := range m.Episodes {
			if i == summaryTitles {
				lines = append(lines, fmt.Sprintf("and %d more", len(m.Episodes)-summaryTitles))
				break
			}
			state := e.Severity
			if !e.ClearedAt.IsZero() {
				state = "resolved"
			}
			lines = append(lines, fmt.Sprintf("- %s (%s)", RedactDeliveryError(e.Title), state))
		}
		return strings.Join(append(lines, "Open: "+AttentionURL(base, "/status")), "\n")
	}
	e := m.Episodes[0]
	since := "Since " + e.OpenedAt.UTC().Format("2006-01-02 15:04 UTC")
	if m.Resolved() {
		return strings.Join([]string{
			"[RESOLVED] " + RedactDeliveryError(e.Title),
			since + ", cleared after " + e.ClearedAt.Sub(e.OpenedAt).Round(time.Minute).String(),
			"Open: " + AttentionURL(base, "/status?tab=history"),
		}, "\n")
	}
	lines := []string{"[" + strings.ToUpper(e.Severity) + "] " + RedactDeliveryError(e.Title)}
	if d := AttentionDetail(e.Kind, e.Detail); d != "" {
		lines = append(lines, d)
	}
	return strings.Join(append(lines, since, "Open: "+AttentionURL(base, itemPath)), "\n")
}
