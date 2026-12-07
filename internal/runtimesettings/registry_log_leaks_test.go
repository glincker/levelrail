package runtimesettings

import "testing"

func TestLeakWindowHasAFloor(t *testing.T) {
	var def Definition
	for _, d := range Definitions() {
		if d.Key == KeySecretLeakWindow {
			def = d
		}
	}
	if def.CheckValue == nil {
		t.Fatal("window has no check")
	}
	if def.CheckValue("2s") == nil {
		t.Fatal("2s accepted, want a floor of one minute")
	}
	if err := def.CheckValue("1m"); err != nil {
		t.Fatal(err)
	}
}
