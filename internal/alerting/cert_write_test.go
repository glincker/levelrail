package alerting

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeCertWrites struct{ rows []CertWriteFailure }

func (f *fakeCertWrites) CertWriteFailures(context.Context) ([]CertWriteFailure, error) {
	return f.rows, nil
}

func TestEvaluateCertWriteFailingFiresOnceAndResolves(t *testing.T) {
	now := time.Now()
	src := &fakeCertWrites{rows: []CertWriteFailure{{Domain: "example.com", Class: "disk_full"}}}
	rule := Rule{ID: "r1", Kind: KindCertWriteFailing}
	next, notice, err := EvaluateCertWriteFailing(t.Context(), src, rule, now)
	if err != nil {
		t.Fatal(err)
	}
	if !next.Firing || !strings.Contains(notice, "example.com (disk full)") {
		t.Fatalf("firing=%v notice=%q", next.Firing, notice)
	}
	again, _, err := EvaluateCertWriteFailing(t.Context(), src, next, now.Add(time.Minute))
	if err != nil || !again.Firing || again.FiringSince == nil || !again.FiringSince.Equal(*next.FiringSince) {
		t.Fatalf("second tick must keep the same firing episode: %+v err=%v", again, err)
	}
	src.rows = nil
	done, notice, err := EvaluateCertWriteFailing(t.Context(), src, again, now.Add(2*time.Minute))
	if err != nil || done.Firing || notice != "" {
		t.Fatalf("resolved firing=%v notice=%q err=%v", done.Firing, notice, err)
	}
}
