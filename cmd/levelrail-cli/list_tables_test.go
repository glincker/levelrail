package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestBackupTableReadableSizeAndAge(t *testing.T) {
	var out bytes.Buffer
	printBackupHistoryTable(&out, []backupHistoryResource{{ID: "bkp_1", Status: "succeeded", SizeBytes: 5 << 20, StartedAt: "2020-01-01T00:00:00Z"}})
	got := out.String()
	if !strings.Contains(got, "5.0 MiB") || !strings.Contains(got, "d ago") || strings.Contains(got, "2020-01-01") {
		t.Errorf("table = %q, want readable size and age", got)
	}
	if backupSize(0) != "-" || backupAge("") != "-" || backupAge("soon") != "soon" {
		t.Error("empty and unparseable values must stay readable")
	}
}

func TestDomainCertMark(t *testing.T) {
	for cert, want := range map[string]markState{"issued": markOK, "failed": markFail, "expired": markFail, "pending": markWarn, "-": markIdle} {
		if got := domainCertMark(cert); got != want {
			t.Errorf("domainCertMark(%q) = %d, want %d", cert, got, want)
		}
	}
}
