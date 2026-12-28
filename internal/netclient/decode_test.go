package netclient

import (
	"errors"
	"strings"
	"testing"
)

func TestDecodeJSONLimit(t *testing.T) {
	t.Setenv(envMaxBody, "10")
	var out string
	if err := DecodeJSON(strings.NewReader(`"12345678"`), &out); err != nil || out != "12345678" {
		t.Fatalf("at limit: %q, %v", out, err)
	}
	if err := DecodeJSON(strings.NewReader(`"123456789"`), &out); !errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("over limit: %v", err)
	}
	if err := DecodeJSON(strings.NewReader(`"1234`), &out); err == nil || errors.Is(err, ErrBodyTooLarge) {
		t.Fatalf("truncated: %v", err)
	}
}
