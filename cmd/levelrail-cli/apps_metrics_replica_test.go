package main

import "testing"

func TestSplitByReplicaFlag(t *testing.T) {
	rest, ok := splitByReplicaFlag([]string{"web", "--by-replica", "--metric", "cpu_percent"})
	if !ok || len(rest) != 3 || rest[1] != "--metric" {
		t.Fatalf("splitByReplicaFlag = %v %v", rest, ok)
	}
}
