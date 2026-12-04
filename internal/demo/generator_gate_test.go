package demo

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

type countingSink struct{ logs, samples atomic.Int64 }

func (c *countingSink) Publish(telemetry.LogEntry) { c.logs.Add(1) }

func (c *countingSink) WriteSamples(context.Context, []telemetry.Sample) error {
	c.samples.Add(1)
	return nil
}

func TestGeneratorIdlesWithoutVisitors(t *testing.T) {
	t.Parallel()
	for _, wanted := range []bool{false, true} {
		sink := &countingSink{}
		var asked atomic.Int64
		gate := func() bool { asked.Add(1); return wanted }
		g := &Generator{Services: []string{"web"}, Logs: sink, Samples: sink, LogEvery: time.Millisecond, SampleEvery: time.Millisecond, LogsWanted: gate, SamplesWanted: gate}
		ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
		g.Run(ctx)
		cancel()
		if asked.Load() == 0 {
			t.Fatal("gates were never consulted")
		}
		if got := sink.logs.Load() > 0 && sink.samples.Load() > 0; got != wanted {
			t.Fatalf("wanted = %v, logs = %d samples = %d", wanted, sink.logs.Load(), sink.samples.Load())
		}
	}
}
