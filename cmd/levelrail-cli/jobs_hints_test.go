package main

import (
	"strings"
	"testing"
)

func TestJobNextStepHints(t *testing.T) {
	var b strings.Builder
	printRunsTable(&b, nil, "web", "nightly sync", "")
	if want := "jobs run web 'nightly sync'"; !strings.Contains(b.String(), want) {
		t.Errorf("history = %q, want %q", b.String(), want)
	}

	b.Reset()
	printRunsTable(&b, nil, "web", "", "failed")
	if !strings.Contains(b.String(), "drop --status") {
		t.Errorf("filtered history = %q", b.String())
	}

	b.Reset()
	printJob(&b, scheduledTaskResource{Name: "n", ServiceName: "web"})
	if strings.Contains(b.String(), "jobs logs") {
		t.Errorf("healthy job suggests logs: %q", b.String())
	}

	b.Reset()
	printJob(&b, scheduledTaskResource{Name: "n", ServiceName: "web", ConsecutiveFailures: 2})
	if !strings.Contains(b.String(), "jobs logs web n") {
		t.Errorf("failing job = %q", b.String())
	}
}
