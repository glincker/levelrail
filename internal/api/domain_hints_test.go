package api

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestDNSHintFor(t *testing.T) {
	expected := []string{"203.0.113.10"}
	cases := []struct {
		name       string
		domain     string
		lookup     lookupHostFunc
		status     string
		wantRecord string
	}{
		{"match", "a.example.com", func(context.Context, string) ([]string, error) { return []string{"203.0.113.10"}, nil }, "ok", ""},
		{"mismatch", "a.example.com", func(context.Context, string) ([]string, error) { return []string{"198.51.100.7"}, nil }, "mismatch", "A"},
		{"missing", "a.example.com", func(context.Context, string) ([]string, error) { return nil, errors.New("no such host") }, "missing", "A"},
		{"aaaa only", "a.example.com", func(context.Context, string) ([]string, error) { return []string{"2001:db8::1"}, nil }, "mismatch", "A"},
		{"timeout", "a.example.com", func(context.Context, string) ([]string, error) {
			return nil, context.DeadlineExceeded
		}, "unknown", ""},
		{"wildcard", "*.example.com", func(context.Context, string) ([]string, error) { return nil, errors.New("x") }, "wildcard", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := newDomainDNSHint(context.Background(), tc.lookup, tc.domain, expected)
			if got.Status != tc.status {
				t.Fatalf("status = %q, want %q", got.Status, tc.status)
			}
			rec := ""
			if got.Record != nil {
				rec = got.Record.Type
				if got.Record.Value != "203.0.113.10" || got.Record.Name != tc.domain {
					t.Fatalf("record = %+v", got.Record)
				}
			}
			if rec != tc.wantRecord {
				t.Fatalf("record type = %q, want %q", rec, tc.wantRecord)
			}
		})
	}
	if got := newDomainDNSHint(context.Background(), nil, "a.example.com", nil); got.Status != "unknown" {
		t.Fatalf("no expected addresses: %q", got.Status)
	}
}

func TestSuggestDomainPort(t *testing.T) {
	cases := []struct {
		name      string
		saved     int
		listening []int
		exposed   []string
		port      int
		source    string
		matches   bool
		alts      []int
	}{
		{"listener wins", 3000, []int{8080}, []string{"80/tcp"}, 8080, portSourceListener, false, []int{80}},
		{"expose only", 3000, nil, []string{"8080/tcp", "9000/udp"}, 8080, portSourceExpose, false, nil},
		{"several expose keeps saved", 3000, nil, []string{"80/tcp", "443/tcp"}, 3000, portSourceSaved, true, []int{80, 443}},
		{"saved matches", 8080, []int{8080}, nil, 8080, portSourceListener, true, nil},
		{"saved only", 3000, nil, nil, 3000, portSourceSaved, true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := suggestDomainPort(tc.saved, tc.listening, tc.exposed)
			if got == nil || got.Port != tc.port || got.Source != tc.source || got.Matches != tc.matches || got.Saved != tc.saved {
				t.Fatalf("got %+v", got)
			}
			if !reflect.DeepEqual(got.Alternatives, tc.alts) {
				t.Fatalf("alternatives = %v, want %v", got.Alternatives, tc.alts)
			}
		})
	}
	if suggestDomainPort(0, nil, nil) != nil {
		t.Fatal("expected no hint without any source")
	}
}
