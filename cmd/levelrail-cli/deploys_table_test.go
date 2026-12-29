package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestPrintDeployAttemptsShort(t *testing.T) {
	var out bytes.Buffer
	printDeployAttemptsShort(&out, []deployAttemptResource{{
		ID: "dep_1", Image: "web:1", Source: "webhook", Status: "failed",
		StartedAt: time.Now().Add(-3 * time.Hour), Error: strings.Repeat("x", 200) + "\nsecond line",
	}})
	got := out.String()
	for _, want := range []string{"TRIGGER", "dep_1", "failed", "webhook", "3h", "..."} {
		if !strings.Contains(got, want) {
			t.Errorf("table = %q, want %q", got, want)
		}
	}
	for _, gone := range []string{"web:1", "second line", strings.Repeat("x", defaultErrorWidth)} {
		if strings.Contains(got, gone) {
			t.Errorf("table = %q, want %q left to -o wide", got, gone)
		}
	}
}
