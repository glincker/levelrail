package main

import "testing"

func TestWithAPIPrefix(t *testing.T) {
	cases := map[string]string{
		"/apps":            "/api/v1/apps",
		"/api/v1/apps":     "/api/v1/apps",
		"/healthz":         "/healthz",
		"https://x/apps":   "https://x/apps",
		"//evil.example/a": "//evil.example/a",
	}
	for in, want := range cases {
		if got := withAPIPrefix(in); got != want {
			t.Errorf("withAPIPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDomainListCert(t *testing.T) {
	days := 30
	if got := domainListCert(domainResource{TLSDaysLeft: &days}); got != "issued" {
		t.Errorf("issued: got %q", got)
	}
	if got := domainListCert(domainResource{TLSDaysLeft: &days, TLSOwner: "internal"}); got != "internal (untrusted)" {
		t.Errorf("internal: got %q", got)
	}
	if got := domainListCert(domainResource{}); got != "pending" {
		t.Errorf("pending: got %q", got)
	}
}
