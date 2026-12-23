package network

import "testing"

func TestParseEnabled(t *testing.T) {
	for v, want := range map[string][2]bool{
		"1": {true, true}, " TRUE ": {true, true}, "yes": {true, true}, "on": {true, true},
		"0": {false, true}, "false": {false, true}, "": {false, true}, "enable": {false, false},
	} {
		if on, known := ParseEnabled(v); on != want[0] || known != want[1] {
			t.Errorf("ParseEnabled(%q) = %v %v, want %v %v", v, on, known, want[0], want[1])
		}
	}
}
