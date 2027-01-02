package reconcile

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

type createFailingController struct{ message string }

func (createFailingController) Name() string { return "application/web" }

func (c createFailingController) Reconcile(context.Context) (Result, error) {
	return Result{Conditions: []Condition{{Type: ConditionTypeReady, Status: ConditionFalse, Reason: "CreateFailed", Message: c.message}}}, nil
}

func TestEngine_StoredConditionMessageIsRedacted(t *testing.T) {
	const stored = "zz-stored-value-91827"
	secretmask.Add(stored)
	store := &fakeStore{}
	e := NewEngine(testLogger(), createFailingController{message: `create "web": bad env ` + stored + " password=hunter2hunter2 port is already allocated"})
	e.SetStore(store)

	e.ReconcileAll(context.Background())

	if len(store.lastCond) != 1 {
		t.Fatalf("stored conditions = %+v, want one", store.lastCond)
	}
	got := store.lastCond[0].Message
	if strings.Contains(got, stored) || strings.Contains(got, "hunter2") || !strings.Contains(got, "port is already allocated") {
		t.Errorf("stored message = %q, want the reason with values redacted", got)
	}
}

func TestRedactConditions(t *testing.T) {
	for in, want := range map[string]string{ //nolint:gosec // fake credentials that must be redacted
		"clone https://abc123token@git.example.com/a.git failed":    "clone https://[redacted]@git.example.com/a.git failed",
		"run tool --password hunter2 --port 80":                     "run tool --password [redacted] --port 80",
		"pull access denied: unauthorized: authentication required": "pull access denied: unauthorized: authentication required",
		"pull failed: unauthorized: incorrect username or password": "pull failed: unauthorized: incorrect username or password",
		"unauthorized: token=abc123token is not valid":              "unauthorized: token=[redacted] is not valid",
	} {
		conds := []Condition{{Reason: "CreateFailed", Message: in}}
		if got := RedactConditions(conds)[0].Message; got != want {
			t.Errorf("RedactConditions(%q) = %q, want %q", in, got, want)
		}
		if conds[0].Message != in {
			t.Errorf("the caller's condition was changed to %q", conds[0].Message)
		}
	}
}
