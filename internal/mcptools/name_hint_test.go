package mcptools

import (
	"slices"
	"testing"
)

func TestCloseNames(t *testing.T) {
	got := closeNames("shpo", []string{"shop", "blog", "shpo-worker"})
	if want := []string{"shop", "shpo-worker"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := closeNames("zzzzzz", []string{"shop"}); len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
}
