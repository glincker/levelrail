package main

import "testing"

func TestReplicaNodeListGroupsByNode(t *testing.T) {
	if got := distinctNodes([]string{"", "n1", "n1"}); got != 2 {
		t.Fatalf("distinct = %d", got)
	}
	if got := replicaNodeList([]string{"", "n1", "n1"}); got != "local x1, n1 x2" {
		t.Fatalf("list = %q", got)
	}
}
