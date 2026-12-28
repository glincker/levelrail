package api

import (
	"context"
	"testing"
	"time"
)

func TestDecideWithin(t *testing.T) {
	t.Parallel()
	stuck := make(chan struct{})
	defer close(stuck)
	cases := []struct {
		name   string
		decide func(context.Context) string
		want   string
	}{
		{"answers in time", func(context.Context) string { return "allow" }, "allow"},
		{"ignores its context", func(context.Context) string { <-stuck; return "allow" }, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := decideWithin(context.Background(), 200*time.Millisecond, c.decide); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
