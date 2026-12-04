package fixit

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/diagnose"
)

func openRepair() *RepairSession {
	s := &RepairSession{ID: "r1", App: "web", FailedDeployID: "d1", CurrentDeploy: "d1", Status: RepairOpen}
	s.SetProposals(ProposalsFromCauses(nil, nil))
	return s
}

func TestRepairSessionStopsAtCap(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := openRepair()
	for i, deploy := range []string{"d2", "d3"} {
		if _, err := s.Begin(1, "u", 2, now); err != nil {
			t.Fatalf("begin %d: %v", i, err)
		}
		if _, err := s.Begin(1, "u", 3, now); !errors.Is(err, ErrRepairNotOpen) {
			t.Fatalf("second begin = %v, want not open", err)
		}
		if err := s.Redeployed(deploy, now); err != nil {
			t.Fatal(err)
		}
		if err := s.NotFixed(RepairAttemptStillFailing, "crashed", deploy, 2, now); err != nil {
			t.Fatal(err)
		}
	}
	if s.Status != RepairExhausted {
		t.Fatalf("status = %s", s.Status)
	}
	if _, err := s.Begin(1, "u", 2, now); !errors.Is(err, ErrRepairCapReached) {
		t.Fatalf("begin after cap = %v", err)
	}
	if !s.Covers("d3") || s.Covers("d9") {
		t.Fatal("chain coverage is wrong")
	}
}

func TestRepairSessionAbortAndCloseKeepCount(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := openRepair()
	if _, err := s.Begin(1, "u", 1, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Abort("refused", now); err != nil || len(s.Attempts) != 0 || s.Status != RepairOpen {
		t.Fatalf("abort: %v %+v", err, s)
	}
	if _, err := s.Begin(1, "u", 1, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Redeployed("d2", now); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(now); err != nil {
		t.Fatal(err)
	}
	s.Reopen(1, now)
	if s.Status != RepairExhausted {
		t.Fatalf("reopen must not reset the cap, status = %s", s.Status)
	}
}

func TestJudgeNeedsAHealthySettledNewestRelease(t *testing.T) {
	l := VerifyLimits{Settle: time.Minute, Timeout: 10 * time.Minute}
	ok := Observation{Outcome: ObservedHealthy, Newest: true, AppHealthy: true, SinceFinish: 2 * time.Minute, Elapsed: 3 * time.Minute}
	cases := []struct {
		name string
		edit func(*Observation)
		want Verdict
	}{
		{"healthy", func(*Observation) {}, VerdictFixed},
		{"not settled", func(o *Observation) { o.SinceFinish = time.Second }, VerdictWait},
		{"unhealthy app", func(o *Observation) { o.AppHealthy = false }, VerdictWait},
		{"unhealthy too long", func(o *Observation) { o.AppHealthy, o.Elapsed = false, time.Hour }, VerdictStillFailing},
		{"replaced", func(o *Observation) { o.Newest = false }, VerdictUnverified},
		{"failed", func(o *Observation) { o.Outcome = "failed" }, VerdictStillFailing},
		{"stuck", func(o *Observation) { o.Outcome, o.Elapsed = ObservedInProgress, time.Hour }, VerdictStillFailing},
	}
	for _, c := range cases {
		o := ok
		c.edit(&o)
		if got, _ := Judge(o, l); got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}
}

func TestRepairProposalsKeepNoSecretValues(t *testing.T) {
	const secret = "s3cr3t-value-123"
	causes := []diagnose.Cause{{
		Code: "X", Title: "t", Explanation: "log said " + secret,
		Fixes: []diagnose.Fix{
			{Label: "set it", Kind: diagnose.FixPatch, Changes: []diagnose.Change{{Field: "env.API_TOKEN", From: secret, To: secret}}},
			{Label: "path", Kind: diagnose.FixPatch, Changes: []diagnose.Change{{Field: "git_source.build_path", To: "Dockerfile"}}},
		},
	}}
	got := ProposalsFromCauses(causes, func(s string) string { return strings.ReplaceAll(s, secret, "***") })
	if len(got) != 3 {
		t.Fatalf("proposals = %d", len(got))
	}
	ch := got[0].Changes[0]
	if ch.From != "" || ch.To != "" || !ch.NeedsInput || !ch.FromHidden || strings.Contains(got[0].Explanation, secret) {
		t.Fatalf("secret kept: %+v", got[0])
	}
	if got[1].Appliable || got[1].Kind != ProposalManual {
		t.Fatalf("unsupported field must be advice only: %+v", got[1])
	}
}
