package main

import (
	"maps"
	"testing"
)

func TestMergeNodeLabels(t *testing.T) {
	cur := map[string]string{"region": "eu", "gpu": "true"}
	got, err := mergeNodeLabels(cur, []string{"arm64", "team=ci", "fast", "-gpu"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"region": "eu", "arch": "arm64", "team": "ci", "fast": "true"}
	if !maps.Equal(got, want) {
		t.Fatalf("labels = %v, want %v", got, want)
	}
	if cur["gpu"] != "true" {
		t.Fatal("the current labels must not change")
	}
	if _, err := mergeNodeLabels(nil, []string{"Bad Label"}); err == nil {
		t.Fatal("an invalid label must be refused")
	}
}
