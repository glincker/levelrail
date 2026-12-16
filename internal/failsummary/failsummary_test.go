package failsummary

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/ai"
	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

type memStore struct {
	rows map[string]store.DeployAISummary
}

func (m *memStore) GetDeployAISummary(_ context.Context, id string) (*store.DeployAISummary, error) {
	if r, ok := m.rows[id]; ok {
		return &r, nil
	}
	return nil, nil
}

func (m *memStore) SaveDeployAISummary(_ context.Context, s store.DeployAISummary) error {
	m.rows[s.DeployID] = s
	return nil
}

type fakeProvider struct {
	reply string
	got   []ai.ChatRequest
}

func (p *fakeProvider) Complete(_ context.Context, req ai.ChatRequest, _ ai.TextDeltaFunc) (ai.TurnResult, error) {
	p.got = append(p.got, req)
	return ai.TurnResult{Text: p.reply}, nil
}

type fakeResolver struct {
	configured bool
	p          *fakeProvider
}

func (r fakeResolver) Configured(context.Context) (bool, error)   { return r.configured, nil }
func (r fakeResolver) Chain(context.Context) (ai.Provider, error) { return r.p, nil }

func newTestService(enabled, configured bool, reply string) (*Service, *fakeProvider, *memStore) {
	p := &fakeProvider{reply: reply}
	st := &memStore{rows: map[string]store.DeployAISummary{}}
	svc := New(st, fakeResolver{configured: configured, p: p}, func(context.Context) Settings {
		return Settings{Enabled: enabled, Timeout: 5 * time.Second, MaxLines: 3}
	}, "Platform", nil)
	return svc, p, st
}

func TestFailSummary_RedactsLogsBeforeTheyLeave(t *testing.T) {
	const registered = "s3cr3t-registered-value-91"
	secretmask.Add(registered)
	svc, p, st := newTestService(true, true, "**CAUSE:** the app cannot reach its database\nNEXT: check DATABASE_URL")
	res, err := svc.Summarize(context.Background(), Input{
		DeployID: "d1", AppName: "web", Failed: true, Error: "exit 1",
		LogLines: []string{
			"dropped by the line budget",
			"connecting with " + registered,
			"Authorization: Bearer abcdefghijklmnop123",
			"postgres://user:pa55word@db:5432/app password=hunter2",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.got) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(p.got))
	}
	sent := p.got[0].Messages[0].Content[0].Text
	for _, leak := range []string{registered, "abcdefghijklmnop123", "pa55word", "hunter2", "dropped by the line budget"} {
		if strings.Contains(sent, leak) {
			t.Fatalf("prompt leaked %q:\n%s", leak, sent)
		}
	}
	if !strings.Contains(sent, "exit 1") || len(p.got[0].Tools) != 0 {
		t.Fatalf("prompt lost the error or offered tools:\n%s", sent)
	}
	if res.Summary == nil || res.Summary.Status != store.DeployAISummaryReady ||
		res.Summary.Cause != "the app cannot reach its database" || res.Summary.NextStep != "check DATABASE_URL" {
		t.Fatalf("summary = %+v", res.Summary)
	}
	if _, ok := st.rows["d1"]; !ok {
		t.Fatal("summary was not stored")
	}
	if got := NotificationLine(res.Summary); got != "AI summary: the app cannot reach its database Next: check DATABASE_URL" {
		t.Fatalf("notification line = %q", got)
	}
}

func TestFailSummary_DeciderSkipsWithoutCallingProvider(t *testing.T) {
	cases := []struct {
		name               string
		enabled, configure bool
		in                 Input
		want               string
	}{
		{"off by default", false, true, Input{DeployID: "a", Failed: true, Error: "x"}, core.FailureSummaryDisabled},
		{"no provider", true, false, Input{DeployID: "b", Failed: true, Error: "x"}, core.FailureSummaryNoProvider},
		{"not failed", true, true, Input{DeployID: "c", Error: "x"}, core.FailureSummaryNotFailed},
		{"no evidence", true, true, Input{DeployID: "d", Failed: true}, core.FailureSummaryNoEvidence},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, p, _ := newTestService(tc.enabled, tc.configure, "CAUSE: x")
			res, err := svc.Summarize(context.Background(), tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if res.Reason != tc.want || len(p.got) != 0 || res.Summary != nil {
				t.Fatalf("reason = %q calls = %d summary = %+v, want %q and no call", res.Reason, len(p.got), res.Summary, tc.want)
			}
		})
	}
	svc, p, _ := newTestService(true, true, "CAUSE: first")
	in := Input{DeployID: "e", Failed: true, Error: "x"}
	if _, err := svc.Summarize(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	res, _ := svc.Summarize(context.Background(), in)
	if res.Reason != core.FailureSummaryExists || len(p.got) != 1 {
		t.Fatalf("second automatic run: reason = %q calls = %d", res.Reason, len(p.got))
	}
	in.Force = true
	if res, _ = svc.Summarize(context.Background(), in); res.Reason != core.FailureSummaryRun || len(p.got) != 2 {
		t.Fatalf("forced run: reason = %q calls = %d", res.Reason, len(p.got))
	}
}
