package gpu

import (
	"context"
	"testing"
)

type staticSMI string

func (s staticSMI) Run(context.Context, string, ...string) ([]byte, error) { return []byte(s), nil }

func TestReadings(t *testing.T) {
	got := Readings(context.Background(), staticSMI("0, RTX 4090, 90, 23000, 24000, 71\n1, T4, [N/A], 0, 16000, [N/A]\n"))
	if len(got) != 2 || got[0].TempCelsius != 71 || got[0].VRAMUsedMiB != 23000 || got[1].UtilizationPercent != 0 {
		t.Fatalf("readings = %+v", got)
	}
}
