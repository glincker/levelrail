package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestUncoveredRoutesRatchet fails when the uncovered route count grows past
// the number in ratchet.txt; lower the number when the count shrinks.
func TestUncoveredRoutesRatchet(t *testing.T) {
	gaps, _, err := Uncovered("../..")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("ratchet.txt")
	if err != nil {
		t.Fatal(err)
	}
	limit, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) > limit {
		t.Fatalf("%d API routes have no CLI verb, ratchet allows %d: add a CLI verb for the new route", len(gaps), limit)
	}
}

func TestCoveredMatching(t *testing.T) {
	lits := []string{"/api/v1/apps/{}/alerts", "/api/v1/nodes/"}
	if !covered("/api/v1/apps/{name}/alerts", lits) || !covered("/api/v1/nodes/{id}", lits) {
		t.Fatal("expected both routes covered")
	}
	if covered("/api/v1/apps/{name}/logs", lits) {
		t.Fatal("logs route must not be covered")
	}
}
