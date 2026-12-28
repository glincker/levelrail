package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppendHost(t *testing.T) {
	tests := []struct {
		list, want string
		changed    bool
	}{
		{"", "a.example.com", true},
		{"localhost", "localhost,a.example.com", true},
		{"localhost 127.0.0.1", "localhost 127.0.0.1 a.example.com", true},
		{"localhost,a.example.com", "localhost,a.example.com", false},
		{"*", "*", false},
	}
	for _, tc := range tests {
		got, changed := appendHost(tc.list, "a.example.com")
		if got != tc.want || changed != tc.changed {
			t.Errorf("appendHost(%q) = %q, %v", tc.list, got, changed)
		}
	}
}

func TestDiagnosisNamesOnlyTheAppsOwnHost(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 8000, Domains: []string{"shop.example.com"}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	const log = "You may need to add '%s' to ALLOWED_HOSTS."
	diagnosed := func(hosts ...string) []diagnose.Cause {
		t.Helper()
		var lines []string
		for _, h := range hosts {
			lines = append(lines, fmt.Sprintf(log, h))
		}
		in, _, err := rt.diagnosisInput(ctx, &svc, &store.DeployAttempt{ID: "dep_1", ServiceName: "web", Error: strings.Join(lines, "\n")})
		if err != nil {
			t.Fatal(err)
		}
		return diagnose.Analyze(in)
	}
	own := rt.appOwnHosts(ctx, &svc)
	if ev := repoFixEvidence(diagnose.Input{}, diagnosed("evil.example"), own); ev.RejectedHost != "" {
		t.Errorf("a forged host became a fix: %+v", ev)
	}
	if ev := repoFixEvidence(diagnose.Input{}, diagnosed("evil.example", "shop.example.com"), own); ev.RejectedHost != "shop.example.com" {
		t.Errorf("the real domain was hidden: %+v", ev)
	}
}
