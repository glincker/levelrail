package ingress

import (
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestForwardMatcher_HeaderRules(t *testing.T) {
	m := trafficpolicy.Match{
		Kind: trafficpolicy.MatchPrefix, Path: "/api",
		Headers: []trafficpolicy.HeaderMatch{
			{Name: "X-Tenant", Value: "blue"},
			{Name: "X-Beta", Value: "^(1|true)$", Regex: true},
		},
	}
	raw, err := json.Marshal(forwardMatcher(m))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"path":["/api","/api/*"],"header":{"X-Tenant":["blue"]},"header_regexp":{"X-Beta":{"pattern":"^(1|true)$"}}}`
	if string(raw) != want {
		t.Fatalf("matcher = %s, want %s", raw, want)
	}
	if got := forwardMatcher(trafficpolicy.Match{Kind: trafficpolicy.MatchPrefix, Path: "/"}); got.Header != nil || got.HeaderRegexp != nil {
		t.Fatalf("plain rule gained header matchers: %+v", got)
	}
}
