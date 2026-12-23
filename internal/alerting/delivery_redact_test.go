package alerting

import (
	"strings"
	"testing"
)

func TestRedactDeliveryErrorStripsURLsAndBounds(t *testing.T) {
	in := `Post "https://user:pw@hooks.example.com/services/T0/B0/XXXX?token=abc": dial tcp: timeout` //nolint:gosec // fixture, not a credential
	got := RedactDeliveryError(in)
	for _, leak := range []string{"hooks.example.com", "XXXX", "token=abc", "user:pw"} {
		if strings.Contains(got, leak) {
			t.Fatalf("redacted error leaks %q: %s", leak, got)
		}
	}
	if !strings.Contains(got, "timeout") {
		t.Fatalf("lost the error class: %s", got)
	}
	if n := len([]rune(RedactDeliveryError(strings.Repeat("x", 5000)))); n != maxDeliveryErrorRunes {
		t.Fatalf("not bounded: %d", n)
	}
}

func TestRedactDeliveryErrorCoversQuotedURLWithSpaces(t *testing.T) {
	got := RedactDeliveryError(`Post "https://h.example.com/a b/SECRETTOKEN?x=1": EOF`)
	if strings.Contains(got, "SECRETTOKEN") || strings.Contains(got, "h.example.com") || !strings.Contains(got, "EOF") {
		t.Fatalf("quoted url not redacted: %s", got)
	}
}
