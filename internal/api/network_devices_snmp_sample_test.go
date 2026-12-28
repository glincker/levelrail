package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/snmp"
)

func TestWorstSNMPSample(t *testing.T) {
	got := worstSNMPSample(snmp.Report{
		Supplies:     []snmp.Supply{{Percent: -1}, {Percent: 40}, {Percent: 7}},
		TempsCelsius: []int{31, 58},
	}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if got.SupplyPercent != 7 || got.TempCelsius != 58 || got.At != "2026-01-02T03:04:05Z" {
		t.Fatalf("sample = %+v", got)
	}
	if empty := worstSNMPSample(snmp.Report{}, time.Now()); empty.SupplyPercent != -1 || empty.TempCelsius != -1 {
		t.Fatalf("empty sample = %+v", empty)
	}
}
