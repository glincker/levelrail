package alerting

import (
	"context"
	"testing"
	"time"
)

type figureSource []DatabaseAlertInput

func (f figureSource) DatabaseAlertInputs(context.Context) ([]DatabaseAlertInput, error) {
	return f, nil
}

func TestDatabaseFigureRules(t *testing.T) {
	p := DatabaseAlertPolicy{CacheHitEnabled: true, CacheHitPercent: 90, CacheHitMinBlocks: 100,
		LongQueriesEnabled: true, LongQueriesCount: 2, ConnectionsEnabled: true, ConnectionsPercent: 90}
	cases := []struct {
		name string
		kind Kind
		in   DatabaseAlertInput
		want bool
	}{
		{"low cache", KindDatabaseCacheHitLow, DatabaseAlertInput{CacheHits: 500, CacheReads: 500}, true},
		{"good cache", KindDatabaseCacheHitLow, DatabaseAlertInput{CacheHits: 990, CacheReads: 10}, false},
		{"too little traffic", KindDatabaseCacheHitLow, DatabaseAlertInput{CacheReads: 50}, false},
		{"unknown cache", KindDatabaseCacheHitLow, DatabaseAlertInput{}, false},
		{"long queries", KindDatabaseLongQueries, DatabaseAlertInput{LongQueries: 2, LongQueriesKnown: true}, true},
		{"few long queries", KindDatabaseLongQueries, DatabaseAlertInput{LongQueries: 1, LongQueriesKnown: true}, false},
		{"unknown long queries", KindDatabaseLongQueries, DatabaseAlertInput{LongQueries: 9}, false},
	}
	for _, c := range cases {
		c.in.Name = "db"
		if got := len(DatabaseBreaches(c.kind, SeverityWarning, []DatabaseAlertInput{c.in}, p, false, time.Now())) > 0; got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	for _, kind := range []Kind{KindDatabaseConnectionsSaturated, KindDatabaseCacheHitLow, KindDatabaseLongQueries} {
		r := Rule{ID: "r", Kind: kind, Firing: true}
		next, note, err := EvaluateDatabaseAlert(context.Background(), figureSource{{Name: "db", Unmeasured: true}}, p, r, time.Now())
		if err != nil || !next.Firing || note == "" {
			t.Errorf("%s: unknown figures resolved the rule: %+v %q %v", kind, next, note, err)
		}
		next, _, err = EvaluateDatabaseAlert(context.Background(), figureSource{{Name: "db", LongQueriesKnown: true}}, p, r, time.Now())
		if err != nil || next.Firing {
			t.Errorf("%s: measured healthy figures did not resolve: %v", kind, err)
		}
	}
}
