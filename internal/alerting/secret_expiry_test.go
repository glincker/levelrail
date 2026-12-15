package alerting

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeSecretExpiry struct {
	rows   []ExpiringSecret
	marked []int
}

func (f *fakeSecretExpiry) ExpiringSecrets(context.Context, time.Time) ([]ExpiringSecret, int, error) {
	return f.rows, 14, nil
}

func (f *fakeSecretExpiry) MarkSecretExpiryWarned(_ context.Context, _, _ string, days int) error {
	f.marked = append(f.marked, days)
	f.rows[0].WarnedDays = &days
	return nil
}

func TestEvaluateSecretExpiringFiresOncePerTier(t *testing.T) {
	now := time.Now()
	src := &fakeSecretExpiry{rows: []ExpiringSecret{{App: "web", Key: "API_KEY", ExpiresAt: now.Add(10 * secretExpiryDay)}}}
	rule := Rule{ID: "r1", Kind: KindSecretExpiring}
	step := func(at time.Time, r Rule) (Rule, string) {
		next, notice, err := EvaluateSecretExpiring(t.Context(), src, r, at)
		if err != nil {
			t.Fatal(err)
		}
		return next, notice
	}
	r, notice := step(now, rule)
	if !strings.Contains(notice, "web/API_KEY") {
		t.Fatalf("first notice = %q", notice)
	}
	if _, notice = step(now.Add(time.Hour), r); notice != "" {
		t.Fatalf("same tier fired again: %q", notice)
	}
	if _, notice = step(now.Add(4*secretExpiryDay), r); !strings.Contains(notice, "web/API_KEY") {
		t.Fatalf("7 day tier notice = %q", notice)
	}
	if _, notice = step(now.Add(9*secretExpiryDay+time.Hour), r); !strings.Contains(notice, "web/API_KEY") {
		t.Fatalf("1 day tier notice = %q", notice)
	}
	if _, notice = step(now.Add(11*secretExpiryDay), r); !strings.Contains(notice, "expired") {
		t.Fatalf("expired notice = %q", notice)
	}
	if got := src.marked; len(got) != 4 || got[0] != 14 || got[1] != 7 || got[2] != 1 || got[3] != 0 {
		t.Fatalf("marked tiers = %v", got)
	}
}
