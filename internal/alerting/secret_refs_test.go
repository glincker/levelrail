package alerting

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeSecretRefs struct{ rows []SecretRefHealth }

func (f *fakeSecretRefs) SecretRefHealth(context.Context, time.Duration) ([]SecretRefHealth, error) {
	return f.rows, nil
}

func TestEvaluateSecretRefFailingNamesRefAndResolves(t *testing.T) {
	now := time.Now()
	src := &fakeSecretRefs{rows: []SecretRefHealth{
		{Ref: "vault/apps/web#KEY", Status: "not_found"},
		{Ref: "vault/apps/db#PASS", Status: "ok", OK: true},
	}}
	rule := Rule{ID: "r1", Kind: KindSecretRefFailing}
	next, notice, err := EvaluateSecretRefFailing(t.Context(), src, rule, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(notice, "vault/apps/web#KEY is not found") || strings.Contains(notice, "PASS") {
		t.Fatalf("notice = %q", notice)
	}
	if next.LastValue == nil || *next.LastValue != 1 {
		t.Fatalf("value = %v", next.LastValue)
	}
	src.rows[0].OK = true
	_, notice, err = EvaluateSecretRefFailing(t.Context(), src, next, now.Add(time.Minute))
	if err != nil || notice != "" {
		t.Fatalf("resolved notice = %q err = %v", notice, err)
	}
}
