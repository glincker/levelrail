package main

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
)

func TestTimeMachineSetting(t *testing.T) {
	var got []string
	e := &vmEnv{limaHome: "/x/lima", tmutil: func(_ context.Context, name string, args ...string) ([]byte, error) {
		got = append([]string{name}, args...)
		return []byte("[Excluded] /x/lima"), nil
	}}
	var out bytes.Buffer
	if err := e.timeMachine(context.Background(), "exclude", &out); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/usr/bin/tmutil", "addexclusion", "/x/lima"}; !slices.Equal(got, want) {
		t.Fatalf("ran %v", got)
	}
	if err := e.timeMachine(context.Background(), "status", &out); err != nil || !strings.Contains(out.String(), "excluded") {
		t.Fatalf("status: %v %q", err, out.String())
	}
	if err := e.timeMachine(context.Background(), "on", &out); err == nil {
		t.Fatal("unclear value accepted")
	}
}
