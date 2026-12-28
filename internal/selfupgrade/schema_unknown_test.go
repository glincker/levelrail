package selfupgrade

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestApplyRefusesWhenSchemaUnreadable(t *testing.T) {
	h := newFakeHost(t)
	d := h.deps()
	d.DBSchema = func(context.Context) (int, error) { return 0, errors.New("locked") }
	a, err := Apply(context.Background(), d, req())
	if err == nil || a.Outcome != OutcomeRefused || h.stops != 0 || h.read(h.bin) != "OLD" {
		t.Fatalf("outcome = %s stops = %d err = %v, want refused before any change", a.Outcome, h.stops, err)
	}
	if !strings.Contains(a.Error, "Nothing was changed") {
		t.Errorf("refusal %q gives no next step", a.Error)
	}
}

func TestRollbackKeepsDatabaseWhenSchemaUnreadable(t *testing.T) {
	h := newFakeHost(t)
	h.healthy = func() error { return errors.New("boom") }
	d := h.deps()
	d.DBSchema = func(context.Context) (int, error) {
		if h.stops > 0 {
			return 0, errors.New("locked")
		}
		return h.dbSchema, nil
	}
	a, _ := Apply(context.Background(), d, req())
	if a.Outcome != OutcomeRolledBack || h.restored != 0 || a.DatabaseRestored {
		t.Fatalf("outcome = %s restored = %d, want rolled back with the database kept", a.Outcome, h.restored)
	}
}

func TestSwapFailureNeverRestoresDatabase(t *testing.T) {
	h := newFakeHost(t)
	d := h.deps()
	stop := d.Stop
	// A directory where the new binary is staged fails the swap once.
	d.Stop = func(ctx context.Context) error {
		if h.stops == 0 {
			if err := os.Mkdir(h.bin+".new", 0o700); err != nil {
				t.Fatal(err)
			}
			h.dbSchema = 11
		} else if err := os.Remove(h.bin + ".new"); err != nil {
			t.Fatal(err)
		}
		return stop(ctx)
	}
	a, _ := Apply(context.Background(), d, req())
	if a.Outcome != OutcomeRolledBack || a.FailedStep != StepSwap || h.restored != 0 {
		t.Fatalf("outcome = %s step = %s restored = %d (%s)", a.Outcome, a.FailedStep, h.restored, a.Error)
	}
}

func TestRecoverRecordsTheStepInFlight(t *testing.T) {
	h := newFakeHost(t)
	a := Attempt{ID: "att-1", Outcome: OutcomeRunning, FromSchema: 10, Current: StepStart, Steps: []StepRecord{
		{Name: StepStop, Status: StatusOK}, {Name: StepSwap, Status: StatusOK},
	}}
	got, _ := Recover(context.Background(), h.deps(), a, 0)
	if got.FailedStep != StepStart || got.Current != "" {
		t.Fatalf("failed step = %q current = %q, want %q", got.FailedStep, got.Current, StepStart)
	}
}
