package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestLogPrintersStripTerminalControls(t *testing.T) {
	hostile := "ok\x1b]0;title\x07\x1b[2J\rdone\tcell"
	var out strings.Builder
	if err := printStreamEntry(&out, outputFormat("table"), logStreamEntry{Stream: "stdout", Line: hostile}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "stdout okdone\tcell\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := safeLogText("a\x1b[31m\nb\x1b"); got != "a\nb" {
		t.Fatalf("block: got %q", got)
	}
}

func TestServerTextPrintersStripTerminalControls(t *testing.T) {
	hostile := "x\x1b]0;t\x07\x1b[2J\ry"
	row := []map[string]string{{"name": hostile}}
	printers := map[string]func(w *strings.Builder) error{
		"table": func(w *strings.Builder) error {
			writeResourceTable(w, resourceKind{}, []apiclient.V2Object{{Metadata: apiclient.V2Metadata{Name: hostile}}}, false)
			return nil
		},
		"name": func(w *strings.Builder) error { return renderResult(w, outputName, "", row, nil) },
		"text": func(w *strings.Builder) error { return renderResult(w, outputText, "", row, nil) },
		"log excerpt": func(w *strings.Builder) error {
			printLogExcerpt(w, apiclient.LogExcerpt{Lines: []string{hostile}, Matched: 1})
			return nil
		},
		"upgrade": func(w *strings.Builder) error {
			printUpgradeAttempt(w, apiclient.SelfUpgradeAttempt{Error: hostile})
			return nil
		},
		"run output": func(w *strings.Builder) error {
			writeOutputDelta(w, "", hostile)
			return nil
		},
	}
	for name, print := range printers {
		var out strings.Builder
		if err := print(&out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := out.String(); strings.ContainsAny(got, "\x1b\x07\r") || !strings.Contains(got, "xy") {
			t.Errorf("%s: got %q", name, got)
		}
	}

	var out strings.Builder
	if err := renderResult(&out, outputJSON, "", row, nil); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, `\u001b`) || !strings.Contains(got, `\r`) {
		t.Errorf("json output must keep the value, got %q", got)
	}
}
