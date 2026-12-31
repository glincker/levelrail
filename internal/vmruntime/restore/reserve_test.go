package restore

import (
	"strings"
	"testing"
)

func TestReserveFitsTheArchive(t *testing.T) {
	def, err := LimitsFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	small := def.ForArchive(50 << 20)
	if small.Reserve != 1<<30 || def.ForArchive(100<<30).Reserve != def.Reserve {
		t.Fatalf("%d", small.Reserve)
	}
	chosen, err := LimitsFromEnv(func(k string) (string, bool) { return "7", k == EnvReserveGiB })
	if err != nil || chosen.ForArchive(1).Reserve != 7<<30 {
		t.Fatalf("a chosen reserve stays: %+v %v", chosen, err)
	}
	if _, err := small.Within(401158144); err == nil || !strings.Contains(err.Error(), "0.4 GiB") || strings.Contains(err.Error(), "bytes") {
		t.Fatalf("%v", err)
	}
}
