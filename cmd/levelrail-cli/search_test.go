package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestFlagsFirst(t *testing.T) {
	got := flagsFirst([]string{"restart", "api", "--kind", "action", "--json", "--limit=5"})
	want := []string{"--kind", "action", "--json", "--limit=5", "restart", "api"}
	if !slices.Equal(got, want) {
		t.Fatalf("flagsFirst = %v, want %v", got, want)
	}
}

func TestPrintSearchHitsShowsReadingAndCommand(t *testing.T) {
	var out bytes.Buffer
	printSearchHits(&out, "levelrail-cli", apiclient.SearchResponse{
		Total:          1,
		Hits:           []apiclient.SearchHit{{Kind: "action", Title: "Restart blog", Action: &apiclient.SearchActionInfo{Ability: "deploy", Confirm: true, CLI: "apps restart blog"}}},
		Interpretation: &apiclient.SearchInterpretation{Parts: []apiclient.SearchPart{{Type: "verb", Value: "restart"}, {Type: "text", Value: "blog"}}},
	})
	for _, want := range []string{"understood as: verb=restart, text=blog", "levelrail-cli apps restart blog"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestSearchLocale(t *testing.T) {
	env := map[string]string{"LANG": "de_DE.UTF-8", "TZ": "Europe/Berlin"}
	locale, tz := searchLocale(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if locale != "de-DE" || tz != "Europe/Berlin" {
		t.Errorf("searchLocale = %q, %q", locale, tz)
	}
}
