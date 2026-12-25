package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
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
	got = flagsFirst([]string{"restart", "--json", "--", "-api", "--limit=5"})
	want = []string{"--json", "--", "restart", "-api", "--limit=5"}
	if !slices.Equal(got, want) {
		t.Fatalf("flagsFirst with -- = %v, want %v", got, want)
	}
}

func TestSearchCLIRunsTheSuggestedCommandForm(t *testing.T) {
	for _, q := range []string{"-api", "--dry-run", "saved", "help"} {
		var got string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.URL.Query().Get("q")
			_, _ = io.WriteString(w, `{"hits":[],"total":0}`)
		}))
		var stdout, stderr bytes.Buffer
		code := runSearch("levelrail-cli", []string{"--api-url", srv.URL, "--token", "t", "--", q}, &stdout, &stderr, func(string) (string, bool) { return "", false })
		srv.Close()
		if code != exitOK || got != q {
			t.Errorf("search -- %q: exit %d, sent %q: %s", q, code, got, stderr.String())
		}
	}
}

func TestSearchCLIStripsTerminalEscapesFromServerText(t *testing.T) {
	const esc = "\x1b[2J"
	var out bytes.Buffer
	printSearchHits(&out, "levelrail-cli", "", apiclient.SearchResponse{
		Hits:           []apiclient.SearchHit{{Kind: "app" + esc, Title: "blog" + esc, Subtitle: "sub" + esc}},
		Interpretation: &apiclient.SearchInterpretation{Parts: []apiclient.SearchPart{{Type: "text", Value: "blog" + esc}}},
	})
	printAlternatives(&out, "levelrail-cli", "", []apiclient.SearchAlternative{{Type: "closest", Query: "shop" + esc}, {Type: "logs", Query: "boom" + esc}})
	if strings.ContainsRune(out.String(), '\x1b') {
		t.Errorf("escape sequence reached the terminal: %q", out.String())
	}
}

func TestPrintSearchHitsShowsReadingAndCommand(t *testing.T) {
	var out bytes.Buffer
	printSearchHits(&out, "levelrail-cli", "", apiclient.SearchResponse{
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

func TestSearchCLIShowsTheWayOutOfNoMatches(t *testing.T) {
	for name, tc := range map[string]struct {
		body, kind string
		want, not  []string
	}{
		"typo": {
			body: `{"hits":[],"total":0,"alternatives":[{"type":"closest","query":"shop"},{"type":"fewer_words","query":"it's"},{"type":"closest","query":"-api"},{"type":"closest","query":"saved"}]}`,
			kind: "app",
			want: []string{"no matches", "did you mean:", "levelrail-cli search --kind 'app' -- 'shop'", `levelrail-cli search --kind 'app' -- 'it'\''s'`, "-- '-api'", "-- 'saved'"},
			not:  []string{"logs find"},
		},
		"error text": {
			body: `{"hits":[],"total":0,"alternatives":[{"type":"logs","query":"connection refused"}]}`,
			want: []string{"search the logs:", "levelrail-cli logs find --q 'connection refused'"},
			not:  []string{"did you mean"},
		},
		"server sends no alternatives": {
			body: `{"hits":[],"total":0}`,
			want: []string{"no matches"},
			not:  []string{"did you mean", "logs"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			args := []string{"shpo", "--api-url", srv.URL, "--token", "t"}
			if tc.kind != "" {
				args = append(args, "--kind", tc.kind)
			}
			var stdout, stderr bytes.Buffer
			if code := runSearch("levelrail-cli", args, &stdout, &stderr, func(string) (string, bool) { return "", false }); code != exitOK {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			for _, w := range tc.want {
				if !strings.Contains(stdout.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, stdout.String())
				}
			}
			for _, w := range tc.not {
				if strings.Contains(stdout.String(), w) {
					t.Errorf("output has %q:\n%s", w, stdout.String())
				}
			}
		})
	}
}
