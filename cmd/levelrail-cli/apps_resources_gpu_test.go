package main

import "testing"

func TestParseGPUFlag(t *testing.T) {
	if got, err := parseGPUFlag("all"); err != nil || got.Count != -1 {
		t.Fatalf("all = %v, %v", got, err)
	}
	if got, err := parseGPUFlag("off"); err != nil || got != nil {
		t.Fatalf("off = %v, %v", got, err)
	}
	if _, err := parseGPUFlag("0"); err == nil {
		t.Fatal("0 should be refused")
	}
}
