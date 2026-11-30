package placement

import "testing"

func TestFilterSkipsRelayOnlyNode(t *testing.T) {
	c := Candidate{ID: "n1", Schedulable: true, Online: true, RelayOnly: true}
	if got := Filter(c, Request{}); got != "cluster agent node" {
		t.Fatalf("got %q", got)
	}
}
