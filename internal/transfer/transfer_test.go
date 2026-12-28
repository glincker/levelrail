package transfer

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestPeriodStart(t *testing.T) {
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for day, want := range map[int]string{1: "2026-03-01", 10: "2026-03-10", 15: "2026-02-15"} {
		if got := PeriodStart(now, day).Format(dayLayout); got != want {
			t.Errorf("billing day %d = %s, want %s", day, got, want)
		}
	}
}

func TestAccumulateHandlesCounterReset(t *testing.T) {
	at := time.Date(2026, 3, 1, 23, 59, 0, 0, time.UTC)
	state, days := accumulate(store.TransferState{LastRx: 100, LastTx: 100}, []reading{
		{at: at, rx: 150, tx: 400},
		{at: at.Add(2 * time.Minute), rx: 20, tx: 30},
	})
	if len(days) != 2 || days[0].Rx != 50 || days[0].Tx != 300 || days[1].Rx != 20 || days[1].Tx != 30 {
		t.Fatalf("days = %+v", days)
	}
	if state.LastRx != 20 {
		t.Fatalf("cursor = %+v", state)
	}
}

func TestUsageAlert(t *testing.T) {
	forecast := int64(2 * gigabyte)
	u := Usage{HasPlan: true, Plan: store.TransferPlan{AllowanceGB: 1}, UsedBytes: gigabyte / 2}
	if u.Alert(80) {
		t.Fatal("half used with no forecast must not alert")
	}
	u.ForecastBytes = &forecast
	if !u.Alert(80) {
		t.Fatal("forecast over the allowance must alert")
	}
}
