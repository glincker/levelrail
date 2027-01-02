package platformreceipt

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var from = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(h int) time.Time { return from.Add(time.Duration(h) * time.Hour) }

func TestComputeNothingReadIsNotMeasured(t *testing.T) {
	r := Compute(Input{From: from, To: at(24)})
	for name, s := range map[string]Status{
		"idle": r.IdleSleep.Status, "wakes": r.Wakes.Status, "unhealthy": r.UnhealthyRestarts.Status,
		"stopped": r.StoppedRestarts.Status, "rollbacks": r.AutoRollbacks.Status,
		"proven": r.RestoreProvenBackups.Status, "requests": r.RequestsServedOnWake.Status,
	} {
		if s != NotMeasured {
			t.Errorf("%s = %q, want %q", name, s, NotMeasured)
		}
	}
}

func TestComputeSleepAndWakes(t *testing.T) {
	mem, ms := int64(100), int64(900)
	ev := func(id int64, name, kind, reason string, h int) store.SleepEvent {
		return store.SleepEvent{ID: id, ServiceName: name, Kind: kind, Reason: reason, At: at(h)}
	}
	sampled := ev(1, "a", store.SleepEventSlept, store.SleepReasonIdleTimeout, -2)
	sampled.MemoryBytes = &mem
	woke := ev(2, "a", store.SleepEventWoke, store.SleepReasonRequest, 1)
	woke.WakeLatencyMs = &ms
	r := Compute(Input{
		From: from, To: at(10),
		Asleep: []Resource{{Kind: store.SleepResourceApp, Name: "b"}},
		Sleep: Source[store.SleepEvent]{Read: true, CompleteFrom: at(2), Rows: []store.SleepEvent{
			woke, sampled,
			ev(3, "b", store.SleepEventSlept, store.SleepReasonIdleTimeout, 8),
			// Not asleep now and never woke, so the end is unknown.
			ev(4, "c", store.SleepEventSlept, store.SleepReasonIdleTimeout, 3),
			ev(5, "d", store.SleepEventSlept, store.SleepReasonManual, 3),
			ev(6, "d", store.SleepEventWoke, store.SleepReasonManual, 4),
		}},
	})
	got := r.IdleSleep
	if got.Status != AtLeast || got.Sleeps != 2 || got.AsleepSeconds != 3*3600 || got.MeasuredSeconds != 3600 {
		t.Errorf("idle = %+v", got)
	}
	if got.MemoryByteSeconds == nil || *got.MemoryByteSeconds != 100*3600 {
		t.Errorf("memory byte seconds = %v", got.MemoryByteSeconds)
	}
	if w := r.Wakes; w.Wakes != 1 || w.Timed != 1 || w.P95Ms == nil || *w.P95Ms != ms {
		t.Errorf("wakes = %+v", w)
	}
}

func TestComputeCounts(t *testing.T) {
	heal := func(detail string, h int) store.AppEvent {
		return store.AppEvent{Kind: store.AppEventSelfHeal, Detail: detail, CreatedAt: at(h)}
	}
	stamp := at(1).Format(time.RFC3339)
	r := Compute(Input{
		From: from, To: at(10),
		Events: Source[store.AppEvent]{Read: true, Rows: []store.AppEvent{
			heal("liveness_failed: x", 1), heal("container_stopped: x", 1), heal("config_drift: x", 1), heal("liveness_failed: x", 10),
		}},
		Attempts: Source[store.DeployAttempt]{Read: true, Rows: []store.DeployAttempt{
			{Source: store.DeployAttemptSourceAutoRollback, Status: store.DeployAttemptStatusSucceeded, StartedAt: at(1)},
			{Source: store.DeployAttemptSourceAutoRollback, Status: store.DeployAttemptStatusFailed, StartedAt: at(1)},
		}},
		Drills: Source[store.BackupDrill]{Read: true, Rows: []store.BackupDrill{
			{BackupHistoryID: "b1", Status: store.DrillStatusPassed, RestoreOK: true, FinishedAt: stamp},
			{BackupHistoryID: "b2", Status: store.DrillStatusPassed, FinishedAt: stamp},
		}},
		Restores: Source[store.RestoreHistory]{Read: true, Rows: []store.RestoreHistory{
			{ID: "r1", BackupHistoryID: "b1", Status: store.BackupStatusSucceeded, FinishedAt: stamp},
			{ID: "r2", BackupHistoryID: "b3", Status: store.BackupStatusSucceeded, FinishedAt: stamp},
		}},
		Verifications: Source[store.RestoreVerification]{Read: true, Rows: []store.RestoreVerification{
			{RestoreHistoryID: "r1", Verdict: store.RestoreVerdictPass},
			{RestoreHistoryID: "r2", Verdict: store.RestoreVerdictFail},
		}},
	})
	for name, c := range map[string]Count{
		"unhealthy": r.UnhealthyRestarts, "stopped": r.StoppedRestarts,
		"rollbacks": r.AutoRollbacks, "proven": r.RestoreProvenBackups,
	} {
		if c != (Count{Status: Measured, N: 1}) {
			t.Errorf("%s = %+v, want 1 measured", name, c)
		}
	}
}
