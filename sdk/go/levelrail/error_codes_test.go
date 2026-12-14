package levelrail

import (
	"errors"
	"fmt"
	"testing"
)

func TestIsCode(t *testing.T) {
	wrapped := fmt.Errorf("deploy: %w", &APIError{Status: 429, Code: "rate_limited"})
	if !IsCode(wrapped, ErrorCodeRateLimited) {
		t.Fatal("wrapped APIError with rate_limited not matched")
	}
	if IsCode(wrapped, ErrorCodeNotFound) {
		t.Fatal("different code matched")
	}
	if IsCode(errors.New("plain"), ErrorCodeNotFound) || IsCode(nil, ErrorCodeNotFound) {
		t.Fatal("non API error matched")
	}
}
