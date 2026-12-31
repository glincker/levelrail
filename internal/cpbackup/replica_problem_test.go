package cpbackup

import (
	"strings"
	"testing"
	"time"
)

func TestReplicaProblemOnlyAfterIntervalAndGrace(t *testing.T) {
	now := time.Now()
	r := &Replicator{Interval: time.Minute, lastToken: "new", pendingFrom: now.Add(-time.Hour)}
	r.status.LastError = "upload refused"
	s := &Service{Replica: r, Opts: Options{Grace: time.Minute}}

	if got := s.replicaProblem(now); !strings.Contains(got, "upload refused") {
		t.Fatalf("stale replica = %q", got)
	}
	r.pendingFrom = now.Add(-90 * time.Second)
	if got := s.replicaProblem(now); got != "" {
		t.Fatalf("inside grace = %q", got)
	}
	s.Replica = nil
	if got := s.replicaProblem(now); got != "" {
		t.Fatalf("replica off = %q", got)
	}
}
