package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestTableCellsStayOnOneRow(t *testing.T) {
	const raw = "exit 1:\nno such\tfile"
	const flat = "exit 1: no such file"
	cases := map[string]func(io.Writer){
		"scheduled task command": func(w io.Writer) {
			printScheduledTasksTable(w, "web", []scheduledTaskResource{{Command: []string{raw}}})
		},
		"compose schedule command": func(w io.Writer) {
			printComposeSchedules(w, []apiclient.ComposeSchedule{{Command: []string{raw}}})
		},
		"job command": func(w io.Writer) {
			_, _ = io.WriteString(w, jobTarget(scheduledTaskResource{Command: []string{raw}})+"\n")
		},
		"image job command": func(w io.Writer) { _, _ = io.WriteString(w, imageJobCommandCell(raw, false)+"\n") },
		"condition message": func(w io.Writer) { printConditionsHuman(w, []conditionResource{{Message: raw}}) },
		"model message": func(w io.Writer) {
			printModelsTable(w, []apiclient.ModelResource{{Status: apiclient.ModelStatusResource{Message: raw}}})
		},
		"cleanup error":  func(w io.Writer) { printCleanupRunsTable(w, []apiclient.CleanupRunResource{{Error: raw}}) },
		"silence reason": func(w io.Writer) { printSilences(w, []apiclient.SilenceResource{{Reason: raw}}) },
	}
	for name, print := range cases {
		var buf bytes.Buffer
		print(&buf)
		if !strings.Contains(buf.String(), flat) {
			t.Errorf("%s: %q does not hold %q on one row", name, buf.String(), flat)
		}
	}
}

func TestCutCellsKeepWholeRunes(t *testing.T) {
	long := strings.Repeat("\u00e9", 200)
	for name, got := range map[string]string{
		"error":    errorCell(long),
		"template": tuClip(long, 9),
		"cut":      cutRunes(long, 60, "..."),
	} {
		if !utf8.ValidString(got) || utf8.RuneCountInString(got) >= 200 {
			t.Errorf("%s = %q, want a shorter valid string", name, got)
		}
	}
}
