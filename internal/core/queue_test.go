package core

import (
	"context"
	"errors"
	"slices"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
)

func TestRoundRobinSharesByGroup(t *testing.T) {
	in := []QueueEntry{{"a1", "a"}, {"a2", "a"}, {"a3", "a"}, {"b1", "b"}, {"c1", "c"}, {"b2", "b"}}
	got := RoundRobin(in)
	want := []string{"a1", "b1", "c1", "a2", "b2", "a3"}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

type orderer struct {
	api.Placement
	ids []string
	err error
}

func (o orderer) OrderQueue(context.Context, []QueueEntry) ([]string, error) { return o.ids, o.err }

func TestOrderQueueFallsBackOnBadDecider(t *testing.T) {
	t.Cleanup(Reset)
	in := []QueueEntry{{"a1", "a"}, {"a2", "a"}, {"b1", "b"}}
	for name, o := range map[string]orderer{
		"error":    {err: errors.New("down")},
		"dropped":  {ids: []string{"a1"}},
		"invented": {ids: []string{"a1", "a2", "zz"}},
	} {
		Set(api.Deciders{Placement: o})
		if got := OrderQueue(context.Background(), in); !slices.Equal(got, []string{"a1", "b1", "a2"}) {
			t.Fatalf("%s: order = %v", name, got)
		}
	}
	Set(api.Deciders{Placement: orderer{ids: []string{"b1", "a1", "a2"}}})
	if got := OrderQueue(context.Background(), in); !slices.Equal(got, []string{"b1", "a1", "a2"}) {
		t.Fatalf("decider order ignored: %v", got)
	}
}
