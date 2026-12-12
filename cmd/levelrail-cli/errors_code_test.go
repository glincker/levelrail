package main

import "testing"

func TestWithErrorCode(t *testing.T) {
	if got := withErrorCode("refused", "scan_blocked"); got != "refused (scan_blocked)" {
		t.Fatalf("got %q", got)
	}
	if got := withErrorCode("scan_blocked: no", "scan_blocked"); got != "scan_blocked: no" {
		t.Fatalf("got %q", got)
	}
	if got := withErrorCode("x", ""); got != "x" {
		t.Fatalf("got %q", got)
	}
}
