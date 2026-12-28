package logpattern

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type fake []telemetry.LogEntry

func (f fake) QueryLogs(_ context.Context, _ string, from, to time.Time, _ string) ([]telemetry.LogEntry, error) {
	var out []telemetry.LogEntry
	for _, e := range f {
		if !e.Timestamp.Before(from) && e.Timestamp.Before(to) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f fake) QueryLogsLimited(ctx context.Context, id string, from, to time.Time, q string, _ int) ([]telemetry.LogEntry, bool, error) {
	out, err := f.QueryLogs(ctx, id, from, to, q)
	return out, false, err
}

func TestNewSinceHidesKnownAndMuted(t *testing.T) {
	deploy := time.Unix(100000, 0)
	line := func(d time.Duration, msg string) telemetry.LogEntry {
		return telemetry.LogEntry{Timestamp: deploy.Add(d), Message: "ERROR " + msg}
	}
	logs := fake{line(-time.Minute, "cache miss"), line(time.Minute, "cache miss"), line(time.Minute, "nil pointer"), line(time.Minute, "disk full")}
	muted := map[string]bool{}
	id, _ := telemetry.SignatureOf(line(0, "disk full"))
	muted[id] = true
	got, err := NewSince(context.Background(), logs, "service:web", muted, deploy, deploy.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Patterns) != 1 || got.Muted != 1 {
		t.Fatalf("result = %+v", got)
	}
}
