package alerting

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeUnprotected []UnprotectedResource

func (f fakeUnprotected) UnprotectedBackups(context.Context) ([]UnprotectedResource, error) {
	return f, nil
}

func TestEvaluateBackupUnprotected(t *testing.T) {
	now := time.Now()
	src := fakeUnprotected{{Resource: "orders"}, {Resource: "web/data", NeverRan: true}}
	ctx := context.Background()

	t.Run("never ran counted when on", func(t *testing.T) {
		_, notice, err := EvaluateBackupUnprotected(ctx, src, UnprotectedBackupPolicy{IncludeNeverRan: true}, Rule{ID: "r"}, now)
		if err != nil || !strings.Contains(notice, "orders") || !strings.Contains(notice, "web/data") {
			t.Fatalf("notice %q err %v", notice, err)
		}
	})
	t.Run("never ran ignored when off", func(t *testing.T) {
		next, notice, _ := EvaluateBackupUnprotected(ctx, src, UnprotectedBackupPolicy{}, Rule{ID: "r"}, now)
		if !strings.Contains(notice, "orders") || strings.Contains(notice, "web/data") || !next.Firing {
			t.Fatalf("notice %q firing %v", notice, next.Firing)
		}
		only := fakeUnprotected{{Resource: "web/data", NeverRan: true}}
		next, notice, _ = EvaluateBackupUnprotected(ctx, only, UnprotectedBackupPolicy{}, Rule{ID: "r"}, now)
		if notice != "" || next.Firing {
			t.Fatalf("fired with only never-ran and setting off: %q", notice)
		}
	})
	t.Run("grace period delays firing", func(t *testing.T) {
		r := Rule{ID: "r", ForDuration: time.Hour}
		pol := UnprotectedBackupPolicy{IncludeNeverRan: true}
		next, _, _ := EvaluateBackupUnprotected(ctx, src, pol, r, now)
		if next.Firing || next.PendingSince == nil {
			t.Fatalf("should be pending: %+v", next)
		}
		next, _, _ = EvaluateBackupUnprotected(ctx, src, pol, next, now.Add(61*time.Minute))
		if !next.Firing {
			t.Fatal("should fire after the grace period")
		}
		next, _, _ = EvaluateBackupUnprotected(ctx, fakeUnprotected{}, pol, next, now.Add(62*time.Minute))
		if next.Firing {
			t.Fatal("should resolve once everything is protected")
		}
	})
}
