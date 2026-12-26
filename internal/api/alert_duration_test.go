package api

import "testing"

func TestParseOptionalDurationRefusesNegative(t *testing.T) {
	if _, err := parseOptionalDuration("-5m"); err == nil {
		t.Error("negative duration accepted")
	}
	if d, err := parseOptionalDuration(""); err != nil || d != 0 {
		t.Errorf("empty = %v, %v", d, err)
	}
}
