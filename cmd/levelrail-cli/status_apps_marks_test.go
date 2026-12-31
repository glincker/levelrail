package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/clistyle"
)

func TestPrintStatusAppsMarksHealth(t *testing.T) {
	rows := []statusAppRow{{App: "api", State: "failed", Health: "Failed"}, {App: "web", State: "running", Health: "Running"}}
	style := clistyle.New(clistyle.Mode16, false)
	var out bytes.Buffer
	printStatusApps(&out, style, "lr", rows, time.Now())
	got := out.String()
	for _, want := range []string{"Failed\x1b[", "Running\x1b[", "next: lr apps diagnose api --fix"} {
		if !strings.Contains(got, want) {
			t.Errorf("table = %q, want %q", got, want)
		}
	}

	out.Reset()
	printStatusApps(&out, clistyle.Styler{}, "lr", rows, time.Now())
	if strings.Contains(out.String(), "\x1b[") {
		t.Errorf("unstyled table = %q, want no escapes", out.String())
	}
}
