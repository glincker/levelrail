package docker

import (
	"strings"
	"testing"
)

func TestParseVolumeOwnership(t *testing.T) {
	got, err := parseVolumeOwnership("data", strings.Fields("999 999\n12\n2\n"))
	if err != nil || got.UID != 999 || got.Files != 12 || !got.Mixed {
		t.Fatalf("got %+v %v", got, err)
	}
	if got, err = parseVolumeOwnership("data", strings.Fields("0 0\n12\n1\n")); err != nil || got.Mixed {
		t.Fatalf("one owner = %+v %v", got, err)
	}
	// Without the owner count nothing proves an undo would work.
	for _, out := range []string{"0 0\n12\n", "0 0\n12\n0\n"} {
		if _, err := parseVolumeOwnership("data", strings.Fields(out)); err == nil {
			t.Errorf("%q was accepted", out)
		}
	}
}
