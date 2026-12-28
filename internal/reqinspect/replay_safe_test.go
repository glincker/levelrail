package reqinspect

import (
	"context"
	"errors"
	"testing"
)

func TestSafeQueryDropsCredentials(t *testing.T) {
	if got := SafeQuery("page=2&access_token=abc&X-Amz-Signature=z"); got != "page=2" {
		t.Fatalf("query %q", got)
	}
}

func TestReplaySafeRefusesWrites(t *testing.T) {
	s := NewStore(CurrentLimits, nil)
	_, err := s.ReplaySafe(context.Background(), &Record{Method: "POST"}, SafeTarget{}, func(string) string { return "" })
	if !errors.Is(err, ErrUnsafe) {
		t.Fatalf("err %v", err)
	}
}
