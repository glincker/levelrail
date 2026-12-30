package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cpbackup"
)

func TestRestoreReportWarnsAboutOldCredentials(t *testing.T) {
	rep := cpbackup.RestoreReport{Source: "s3://b/k", Manifest: cpbackup.Manifest{CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}}
	var out bytes.Buffer
	printRestoreReport(&out, rep, true)
	for _, want := range []string{"s3://b/k", "2026-01-02T03:04:05Z", "Rotate or revoke"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q: %s", want, out.String())
		}
	}
	out.Reset()
	rep.DryRun = true
	printRestoreReport(&out, rep, true)
	if strings.Contains(out.String(), "Rotate or revoke") {
		t.Errorf("a dry run restores nothing: %s", out.String())
	}
}
