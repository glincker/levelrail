package main

import (
	"strings"
	"testing"
)

func TestPrintSystemDoctorHumanEndsWithNextCommand(t *testing.T) {
	var out strings.Builder
	printSystemDoctorHuman(&out, "lr", systemDoctorResource{Checks: []doctorCheckResource{
		{Code: "a", Name: "A", Status: "ok", Message: "m"},
		{Code: "disk_space", Name: "Disk", Status: "fail", Message: "full"},
	}})
	if got := out.String(); !strings.HasSuffix(got, "next: lr cleanup list\n") {
		t.Errorf("out = %q, want the fix command last", got)
	}
}
