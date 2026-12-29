package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// stopInstruction keeps the tool list in the request, since providers reject tool history without it.
const stopInstruction = "This question has nearly used its budget. Do not call any more tools. " +
	"Answer now from what you already have, and say what you could not check."

// turnBudget bounds one run of the tool loop. It is read only between model
// calls, so a tool that is running is never cut off.
type turnBudget struct {
	limits Limits
	start  time.Time
	tokens int
}

func (b *turnBudget) add(u Usage) { b.tokens += u.PromptTokens + u.CompletionTokens }

// reached says which limit is nearly used up, or "" while there is room.
func (b *turnBudget) reached(now time.Time) string {
	// ref: d2b6098c52e3
	percent := b.limits.TurnBudgetPercent
	if percent <= 0 || percent > 100 {
		percent = 100
	}
	if limit := b.limits.TurnTokenBudget; limit > 0 && b.tokens*100 >= limit*percent {
		return "token"
	}
	if limit := b.limits.TurnTimeBudget; limit > 0 && now.Sub(b.start) >= limit/100*time.Duration(percent) {
		return "time"
	}
	return ""
}

// finishOverBudget saves the last answer and says why it stopped. Tool calls
// the model still asked for are dropped, never run or queued for approval.
func (e *Engine) finishOverBudget(ctx context.Context, sessionID, msgID, answer, reason string, sink Sink) error {
	note := fmt.Sprintf("I stopped here because this question reached its %s budget.", reason)
	if answer != "" {
		note = "\n\n" + note
	}
	sink.TextDelta(note)
	if err := e.store.SaveAIChatMessage(ctx, store.AIChatMessage{
		ID: msgID, SessionID: sessionID, Role: store.AIChatRoleAssistant, Content: answer + note, CreatedAt: time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("ai: continue turn: save assistant message: %w", err)
	}
	return nil
}
