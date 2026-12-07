package main

import "testing"

func TestActionLinksBaseURL(t *testing.T) {
	t.Setenv("APP_DASHBOARD_URL", "")
	t.Setenv("APP_PUBLIC_HOST", "203.0.113.5")
	if got := actionLinkBaseURL(); got != "" {
		t.Fatalf("derived http address must keep links off, got %q", got)
	}
	t.Setenv("APP_DASHBOARD_URL", "https://lr.example")
	if got := actionLinkBaseURL(); got != "https://lr.example" {
		t.Fatalf("explicit url: %q", got)
	}
}
