package alerting

import (
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestReconcileAttention(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	item := AttentionItemNow{Key: "disk:a", Severity: SeverityCritical, Title: "Disk a"}
	open := store.AttentionEpisode{ID: "e1", Key: "disk:a", Severity: SeverityCritical, Title: "Disk a", OpenedAt: now.Add(-time.Hour)}
	missing := open
	missing.MissingSince = now.Add(-11 * time.Minute)

	tests := []struct {
		name        string
		known       []store.AttentionEpisode
		sample      []AttentionItemNow
		partial     bool
		wantChanged int
		wantCleared bool
	}{
		{"new item opens", nil, []AttentionItemNow{item}, false, 1, false},
		{"same item again changes nothing", []store.AttentionEpisode{open}, []AttentionItemNow{item}, false, 0, false},
		{"gone starts the hold", []store.AttentionEpisode{open}, nil, false, 1, false},
		{"gone past the hold clears", []store.AttentionEpisode{missing}, nil, false, 1, true},
		{"a partial read never clears", []store.AttentionEpisode{missing}, nil, true, 0, false},
		{"coming back ends the hold", []store.AttentionEpisode{missing}, []AttentionItemNow{item}, false, 1, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReconcileAttention(tc.known, tc.sample, tc.partial, 10*time.Minute, now)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tc.wantChanged {
				t.Fatalf("changed = %d, want %d", len(got), tc.wantChanged)
			}
			if len(got) == 1 && got[0].ClearedAt.IsZero() == tc.wantCleared {
				t.Fatalf("cleared_at = %v, want cleared %t", got[0].ClearedAt, tc.wantCleared)
			}
		})
	}
}

func TestPlanAttentionMessages(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ep := func(id, sev string) store.AttentionEpisode {
		return store.AttentionEpisode{ID: id, Severity: sev, Title: id, OpenedAt: now}
	}
	sent := ep("sent", SeverityCritical)
	sent.NotifiedAt = now
	cleared := sent
	cleared.ClearedAt = now
	silenced := ep("quiet", SeverityCritical)
	silenced.Silenced = true
	waiting := ep("later", SeverityCritical)
	waiting.NextAttemptAt = now.Add(time.Minute)

	quiet := []store.AttentionEpisode{ep("low", SeverityWarning), sent, silenced, waiting}
	if got := PlanAttentionMessages(quiet, SeverityCritical, 10, now); len(got) != 0 {
		t.Fatalf("nothing is owed after a restart, got %d", len(got))
	}
	if got := PlanAttentionMessages([]store.AttentionEpisode{cleared}, SeverityCritical, 10, now); len(got) != 1 || !got[0].Resolved() {
		t.Fatalf("want one resolved message, got %+v", got)
	}
	many := []store.AttentionEpisode{ep("a", SeverityCritical), ep("b", SeverityCritical), ep("c", SeverityCritical)}
	got := PlanAttentionMessages(many, SeverityCritical, 2, now)
	if len(got) != 2 || len(got[1].Episodes) != 2 {
		t.Fatalf("over the cap the rest is one summary, got %+v", got)
	}
}

func TestAttentionMessageText(t *testing.T) {
	e := store.AttentionEpisode{Kind: "errors_returned", Severity: SeverityCritical, Title: "web errors", Detail: "panic: password=hunter2"}
	text := AttentionMessage{Episodes: []store.AttentionEpisode{e}}.Text("https://d.example/", "/status?item=x")
	if strings.Contains(text, "hunter2") {
		t.Fatalf("log text left the server: %q", text)
	}
	if !strings.Contains(text, "https://d.example/status?item=x") {
		t.Fatalf("no item link: %q", text)
	}
}
