package vmtop

import "testing"

func TestParseServerUsesTwoSamples(t *testing.T) {
	got := ParseServer("100\n150\n100\n2048\n")
	if got == nil || got.CPUPercent != 50 || got.MemoryMiB != 2 {
		t.Fatalf("%+v", got)
	}
	if ParseServer("100\n2048\n") != nil {
		t.Fatal("a short reading has no row")
	}
}

func TestMemoryUnits(t *testing.T) {
	for in, want := range map[string]float64{"1TiB": 1024 * 1024, "2GiB": 2048, "3MiB": 3, "1024KiB": 1} {
		if got, ok := mib(in); !ok || got != want {
			t.Errorf("%s = %v %t", in, got, ok)
		}
	}
	if _, ok := mib("1048.576kB"); !ok {
		t.Error("kB is a docker unit")
	}
	if _, ok := mib("--"); ok {
		t.Error("unreadable must not count as zero")
	}
}
