package deviceconfig

import (
	"reflect"
	"testing"
)

func TestDiffReportsOnlyChanges(t *testing.T) {
	got := Diff("a\nb\nc\nd", "a\nB\nc\nd\ne")
	want := []Line{{"-", "b"}, {"+", "B"}, {"+", "e"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Diff = %v, want %v", got, want)
	}
}

func TestNormalizeDropsRouterOSHeader(t *testing.T) {
	in := "# 2026-01-02 03:04:05 by RouterOS 7.16\n# software id = X\n/ip address\n"
	if got := string(normalize(KindMikroTik, []byte(in))); got != "# software id = X\n/ip address\n" {
		t.Fatalf("normalize = %q", got)
	}
}
