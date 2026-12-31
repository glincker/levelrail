package main

import "testing"

func TestRecordedTextStripsTerminalControls(t *testing.T) {
	got := recordedText("\x1b]52;c;ZXZpbA==\x07a\x1b[2Jb\r\n\tc\x00")
	if want := "ab\n\tc?"; got != want {
		t.Errorf("recordedText() = %q, want %q", got, want)
	}
}
