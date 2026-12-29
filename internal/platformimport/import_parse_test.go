package platformimport

import (
	"strings"
	"testing"
)

func TestParseMemorySuffixes(t *testing.T) {
	// Repeated because suffix matching used to depend on map order.
	for range 50 {
		for in, want := range map[string]int64{"512mb": 512 << 20, "1gb": 1 << 30, "64kb": 64 << 10, "256MiB": 256 << 20, "1Gi": 1 << 30, "100b": 100, "2g": 2 << 30} {
			if got := parseMemory(in); got != want {
				t.Fatalf("parseMemory(%q) = %d, want %d", in, got, want)
			}
		}
	}
}

func TestParseEnvBlobMultilineQuoted(t *testing.T) {
	got := parseEnvBlob("CERT=\"-----BEGIN-----\nabc==\n-----END-----\"\r\nA=\"x\" # note\nB='open\nC=\"y\"")
	want := []Env{{Key: "CERT", Value: "-----BEGIN-----\nabc==\n-----END-----"}, {Key: "A", Value: "x"}, {Key: "B", Value: "'open"}, {Key: "C", Value: "y"}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i, w := range want {
		if got[i].Key != w.Key || got[i].Value != w.Value {
			t.Errorf("entry %d = %q=%q, want %q=%q", i, got[i].Key, got[i].Value, w.Key, w.Value)
		}
	}
}

func TestBuildPlanRerunSameNamedDatabases(t *testing.T) {
	d := &Discovery{Platform: Coolify, Databases: []Database{
		{SourceID: "one", Name: "postgres", Engine: "postgres", Version: "16"},
		{SourceID: "two", Name: "postgres", Engine: "postgres", Version: "16"},
	}}
	tests := []struct {
		name     string
		existing map[string]string
		create   []string
	}{
		{"first run", nil, []string{"postgres", "postgres-2"}},
		{"second failed last time", map[string]string{"postgres": "postgres:16"}, []string{"postgres-2"}},
		{"complete", map[string]string{"postgres": "postgres:16", "postgres-2": "postgres:16"}, nil},
		{"unrelated holder, complete", map[string]string{"postgres": "mysql:8", "postgres-2": "postgres:16", "postgres-3": "postgres:16"}, nil},
	}
	for _, tt := range tests {
		p := BuildPlan(d, PlanOptions{ExistingDatabases: tt.existing})
		var names []string
		for _, db := range p.Databases {
			names = append(names, db.Name)
		}
		if strings.Join(names, ",") != strings.Join(tt.create, ",") {
			t.Errorf("%s: creates %v, want %v", tt.name, names, tt.create)
		}
	}
}
