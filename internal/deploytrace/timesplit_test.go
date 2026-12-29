package deploytrace

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSplitTime(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	ptr := func(sec int) *time.Time { v := at(sec); return &v }
	step := func(name string, from, to int) store.DeployTraceStep {
		return store.DeployTraceStep{Step: name, Status: store.TraceStatusDone, StartedAt: at(from), EndedAt: at(to)}
	}
	tests := []struct {
		name              string
		in                SplitInput
		work, wait, other int64
		largest           string
		largestMS         int64
	}{
		{name: "nothing recorded", in: SplitInput{}},
		{
			name: "work then readiness",
			in: SplitInput{StartedAt: at(0), FinishedAt: ptr(50), Steps: []store.DeployTraceStep{
				step(StepImagePull, 0, 10), step(StepContainerStart, 10, 12), step(StepReadinessGate, 12, 42),
				step(StepSummary, 0, 50),
			}},
			work: 12000, wait: 30000, other: 8000, largest: WaitReadiness, largestMS: 30000,
		},
		{
			name: "overlap counts as work and probes are not doubled",
			in: SplitInput{StartedAt: at(0), FinishedAt: ptr(20), Steps: []store.DeployTraceStep{
				step(StepImagePull, 0, 10), step(StepReadinessGate, 5, 20), step(StepReadinessProbe, 12, 14),
			}},
			work: 10000, wait: 10000, largest: WaitReadiness, largestMS: 10000,
		},
		{
			name: "queued longer than drain",
			in: SplitInput{QueuedAt: ptr(0), StartedAt: at(60), FinishedAt: ptr(80), Steps: []store.DeployTraceStep{
				step(StepCutover, 60, 70), step(StepDrainOld, 70, 80),
			}},
			work: 10000, wait: 70000, largest: WaitQueued, largestMS: 60000,
		},
		{
			name: "still held",
			in:   SplitInput{StartedAt: at(0), Waiting: WaitHeld, Now: at(9)},
			wait: 9000, largest: WaitHeld, largestMS: 9000,
		},
		{
			name: "running step counts up to now",
			in: SplitInput{StartedAt: at(0), Now: at(15), Steps: []store.DeployTraceStep{
				{Step: StepImagePull, Status: store.TraceStatusRunning, StartedAt: at(0)},
			}},
			work: 15000,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitTime(tc.in)
			if got.WorkMS != tc.work || got.WaitMS != tc.wait || got.OtherMS != tc.other {
				t.Fatalf("work/wait/other = %d/%d/%d, want %d/%d/%d", got.WorkMS, got.WaitMS, got.OtherMS, tc.work, tc.wait, tc.other)
			}
			if got.TotalMS != tc.work+tc.wait+tc.other {
				t.Errorf("total = %d, want the parts to add up", got.TotalMS)
			}
			var kind string
			var ms int64
			if got.LargestWait != nil {
				kind, ms = got.LargestWait.Kind, got.LargestWait.MS
			}
			if kind != tc.largest || ms != tc.largestMS {
				t.Errorf("largest = %q %d, want %q %d", kind, ms, tc.largest, tc.largestMS)
			}
		})
	}
}
