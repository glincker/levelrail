package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDomainHintLines(t *testing.T) {
	var h apiclient.DomainAddHint
	h.Domain = "example.com"
	h.DNS = &struct {
		Status   string   `json:"status"`
		Found    []string `json:"found,omitempty"`
		Expected []string `json:"expected,omitempty"`
		Record   *struct {
			Type  string `json:"type"`
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"record,omitempty"`
	}{Status: "mismatch", Found: []string{"198.51.100.7"}, Expected: []string{"203.0.113.10"}}
	h.DNS.Record = &struct {
		Type  string `json:"type"`
		Name  string `json:"name"`
		Value string `json:"value"`
	}{Type: "A", Name: "example.com", Value: "203.0.113.10"}
	h.Port = &struct {
		Port         int    `json:"port"`
		Source       string `json:"source"`
		Saved        int    `json:"saved"`
		Matches      bool   `json:"matches"`
		Alternatives []int  `json:"alternatives,omitempty"`
	}{Port: 8080, Source: "image EXPOSE", Saved: 3000}
	lines := domainHintLines([]apiclient.DomainAddHint{h})
	if len(lines) != 2 || !strings.Contains(lines[0], "Add record: A example.com -> 203.0.113.10") || !strings.HasPrefix(lines[1], "Port: suggest 8080 (image EXPOSE)") {
		t.Fatalf("lines = %q", lines)
	}
}
