package alerting

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeVulns struct{ hits []VulnHit }

func (f *fakeVulns) NewCriticals(context.Context) ([]VulnHit, error) { return f.hits, nil }

func TestEvaluateVulnNewCritical(t *testing.T) {
	now := time.Now()
	src := &fakeVulns{hits: []VulnHit{{App: "web", IDs: []string{"CVE-2026-1", "CVE-2026-2", "CVE-2026-3", "CVE-2026-4"}}}}
	r := Rule{ID: "r", Kind: KindVulnNewCritical}

	next, notice, err := EvaluateVulnNewCritical(context.Background(), src, r, now)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Firing || !strings.Contains(notice, "web") || !strings.Contains(notice, "CVE-2026-1") || !strings.Contains(notice, "and 1 more") {
		t.Fatalf("firing=%v notice=%q", next.Firing, notice)
	}

	// A redeploy clears the baseline row, so the source reports nothing and the rule resolves.
	src.hits = nil
	next, notice, err = EvaluateVulnNewCritical(context.Background(), src, next, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if next.Firing || notice != "" {
		t.Fatalf("expected resolved, firing=%v notice=%q", next.Firing, notice)
	}
}
