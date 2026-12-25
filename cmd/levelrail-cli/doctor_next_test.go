package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDoctorNext_NamesACommandOnlyWithoutFix(t *testing.T) {
	var buf bytes.Buffer
	printSystemDoctorNext(&buf, "lr", []doctorCheckResource{
		{Name: "Disk", Code: "disk_space", Status: "warn"},
		{Name: "Docker", Code: "docker", Status: "fail"},
		{Name: "Fixed", Code: "x", Status: "fail", Fix: "do it"},
		{Name: "Fine", Code: "y", Status: "ok"},
		{Name: "Unknown", Code: "no_such_check", Status: "fail"},
	})
	out := buf.String()
	if !strings.Contains(out, "Disk: lr cleanup list") || !strings.Contains(out, "Docker: lr doctor explain docker") {
		t.Fatalf("missing next commands: %q", out)
	}
	if strings.Contains(out, "Fixed") || strings.Contains(out, "Fine") || strings.Contains(out, "Unknown") {
		t.Fatalf("listed a check that needs no next command: %q", out)
	}
}
