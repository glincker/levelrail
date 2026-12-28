package main

import (
	"strings"
	"testing"
	"time"
)

func TestDatabaseNames_CompleteAndSuggest(t *testing.T) {
	isolateHome(t)
	stubSpawn(t)
	env := namesEnv(nil)
	now := time.Now()
	key := suggestKey("lr", "default", env)
	recordSuggestNames("lr", key, kindDatabases, []string{"orders"}, now)
	recordSuggestNames("lr", key, kindApps, []string{"order"}, now)

	if kind, _ := completionKindFor([]string{"databases", "get", ""}); kind != kindDatabases {
		t.Fatalf("databases get completes %q", kind)
	}
	got := valueHint("lr", []string{"databases", "get", "ordes"}, "database not found", env, now)
	if !strings.Contains(got, "lr databases get orders?") {
		t.Errorf("hint = %q", got)
	}
}
