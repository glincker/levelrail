package api

import "testing"

func TestDNSValueProblem(t *testing.T) {
	for _, c := range []struct {
		typ, value string
		ok         bool
	}{
		{"A", "203.0.113.5", true},
		{"A", "app.example.com", false},
		{"AAAA", "203.0.113.5", false},
		{"CNAME", "app.example.com", true},
		{"CNAME", "https://app.example.com", false},
		{"MX", "10 mail.example.com", true},
		{"MX", "mail.example.com", false},
		{"SRV", "10 5 5060 sip.example.com", true},
		{"TXT", "anything goes", true},
	} {
		if got := dnsValueProblem(c.typ, c.value) == ""; got != c.ok {
			t.Errorf("%s %q ok = %v, want %v", c.typ, c.value, got, c.ok)
		}
	}
}
