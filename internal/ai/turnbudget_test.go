package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTurnBudgetReached(t *testing.T) {
	start := time.Unix(1000, 0)
	b := turnBudget{start: start, limits: Limits{TurnTokenBudget: 100, TurnTimeBudget: 100 * time.Second, TurnBudgetPercent: 80}}
	if got := b.reached(start.Add(time.Second)); got != "" {
		t.Fatalf("fresh budget = %q", got)
	}
	if got := b.reached(start.Add(80 * time.Second)); got != "time" {
		t.Errorf("at 80s = %q, want time", got)
	}
	b.add(Usage{PromptTokens: 70, CompletionTokens: 10})
	if got := b.reached(start); got != "token" {
		t.Errorf("at 80 tokens = %q, want token", got)
	}
	unlimited := turnBudget{start: start, tokens: 1 << 20}
	if got := unlimited.reached(start.Add(time.Hour)); got != "" {
		t.Errorf("no limits = %q, want none", got)
	}
}

func TestEngine_RunTurn_OverBudgetEndsWithAnswer(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	sessionID := newTestSession(ctx, t, db)

	call := func(id string) []ToolUseCall {
		return []ToolUseCall{{ID: id, Name: "list_apps", Input: json.RawMessage(`{}`)}}
	}
	fp := &fakeProvider{turns: []TurnResult{
		{ToolCalls: call("t1"), StopReason: StopReasonToolUse, Usage: Usage{PromptTokens: 90}},
		{Text: "so far: 2 apps", ToolCalls: call("t2"), StopReason: StopReasonToolUse},
	}}
	tools := &fakeToolExecutor{tools: []ToolSpec{{Name: "list_apps", Traits: ToolTraits{Known: true, ReadOnly: true}}}}
	engine := NewEngine(db, staticChain{p: fp}, tools, "")
	engine.SetLimits(Limits{MaxSteps: 12, ToolOutputMaxBytes: 1024, TurnTokenBudget: 100, TurnBudgetPercent: 80})

	sink := &fakeSink{}
	if err := engine.RunTurn(ctx, sessionID, "how many apps", sink); err != nil {
		t.Fatalf("RunTurn() error = %v", err)
	}
	if len(tools.calls) != 1 {
		t.Fatalf("tool calls = %v, want only the one before the budget ran out", tools.calls)
	}
	msgs, err := db.ListAIChatMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	last := msgs[len(msgs)-1]
	if !strings.HasPrefix(last.Content, "so far: 2 apps") || !strings.Contains(last.Content, "token budget") || len(last.ToolCalls) != 0 {
		t.Fatalf("last message = %+v", last)
	}
	if got := joinTexts(sink.texts); got != last.Content {
		t.Errorf("streamed %q, saved %q", got, last.Content)
	}
}
