package search_test

import (
	"context"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store/storetest"
)

func TestAlternativesWhenNothingMatches(t *testing.T) {
	db := storetest.Open(t)
	svc := search.New(db, nil, staticProvider{search.KindApp, []search.Doc{appDoc("blog", "nginx"), appDoc("vault", "go")}})
	all := search.Caller{PrincipalID: "user:1", Authz: allowFunc(func(string, string, string) bool { return true })}
	blogOnly := search.Caller{PrincipalID: "user:2", Authz: allowFunc(func(_, name, _ string) bool { return name == "blog" })}
	none := search.Caller{PrincipalID: "user:3", Authz: allowFunc(func(string, string, string) bool { return false })}
	ctx := context.Background()

	offers := func(c search.Caller, q string) []search.Alternative {
		t.Helper()
		got, err := svc.Search(ctx, c, search.Request{Q: q})
		if err != nil || len(got.Hits) != 0 {
			t.Fatalf("%q: hits %v, err %v", q, refs(got), err)
		}
		return got.Alternatives
	}

	tests := []struct {
		name   string
		caller search.Caller
		q      string
		want   []search.Alternative
	}{
		{"swapped letters", all, "blgo", []search.Alternative{{Type: search.AlternativeClosest, Query: "blog"}}},
		{"extra word", all, "blog qq", []search.Alternative{{Type: search.AlternativeFewerWords, Query: "blog"}}},
		{"error text", all, "upstream refused zzzzqq", []search.Alternative{{Type: search.AlternativeLogs, Query: "upstream refused zzzzqq"}}},
		{"hidden name", blogOnly, "vualt", nil},
		{"unknown name", blogOnly, "qqzzx", nil},
		{"error text with nothing visible", none, "connection refused", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := offers(tt.caller, tt.q); !slices.Equal(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
