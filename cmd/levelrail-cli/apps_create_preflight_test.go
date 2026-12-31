package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestSplitPreflight(t *testing.T) {
	failed, warnings := splitPreflight([]apiclient.PreflightCheck{
		{ID: "image", Name: "Image x", Status: "fail", Reason: "no such tag"},
		{ID: "dns:a.example.com", Name: "DNS", Status: "fail", Reason: "no record"},
		{ID: "disk", Name: "Disk", Status: "pass", Reason: "ok"},
	})
	if len(failed) != 1 || len(warnings) != 1 {
		t.Errorf("failed = %v, warnings = %v", failed, warnings)
	}
}
