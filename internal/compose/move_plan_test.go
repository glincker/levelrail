package compose

import (
	"slices"
	"testing"
)

func TestStartOrder(t *testing.T) {
	got := StartOrder(map[string][]string{"web": {"api"}, "api": {"db", "cache"}, "db": nil, "cache": {"gone"}})
	if want := []string{"cache", "db", "api", "web"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := StartOrder(map[string][]string{"a": {"b"}, "b": {"a"}}); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("cycle: %v", got)
	}
}
