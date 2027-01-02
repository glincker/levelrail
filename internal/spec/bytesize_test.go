package spec

import "testing"

func TestByteSizeComposeUnits(t *testing.T) {
	for in, want := range map[string]int64{"512kb": 512 << 10, "512MB": 512 << 20, "1gb": 1 << 30, "64m": 64 << 20, "100": 100} {
		if got, err := ParseByteSize(in, 1<<40); err != nil || got != want {
			t.Errorf("ParseByteSize(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"b", "mb", "1bb", "1tb"} {
		if _, err := ParseByteSize(in, 1<<40); err == nil {
			t.Errorf("ParseByteSize(%q) accepted", in)
		}
	}
}
