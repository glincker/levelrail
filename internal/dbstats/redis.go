package dbstats

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// redisInfoScript picks the client and TLS flags from the container, as the key browser does.
// The password rides in REDISCLI_AUTH, never in argv.
const redisInfoScript = `RTLS=""; if [ -f /certs/tls.crt ]; then if command -v dragonfly >/dev/null 2>&1; then RTLS="--tls --cacert /certs/tls.crt"; else RTLS="--tls --insecure -p 6380"; fi; fi; BIN=$(command -v redis-cli || command -v keydb-cli); exec "$BIN" $RTLS INFO memory`

// Sampled reports whether the collector reads statistics from engine.
func Sampled(engine string) bool {
	// ref: d5d2a7fbb0b2
	switch engine {
	case store.EnginePostgres, store.EngineRedis, store.EngineValkey, store.EngineKeyDB, store.EngineDragonfly:
		return true
	}
	return false
}

// parseMemoryInfo reads used_memory and maxmemory from INFO memory output.
func parseMemoryInfo(raw string) ([]metricValue, error) {
	names := map[string]string{"used_memory": telemetry.MetricDBMemoryUsed, "maxmemory": telemetry.MetricDBMemoryMax}
	var out []metricValue
	for _, line := range strings.Split(raw, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		metric, wanted := names[k]
		if !ok || !wanted {
			continue
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", k, err)
		}
		out = append(out, metricValue{Metric: metric, Value: n})
	}
	if len(out) != len(names) {
		return nil, errors.New("memory info incomplete")
	}
	return out, nil
}

func (c *Collector) collectMemory(ctx context.Context, cfg Config, t Target) {
	raw, err := c.run(ctx, cfg, t, redisInfoScript)
	if err != nil {
		c.fail(t.Name, err)
		return
	}
	vals, err := parseMemoryInfo(raw)
	if err != nil {
		c.fail(t.Name, err)
		return
	}
	ts := c.now()
	samples := make([]telemetry.Sample, len(vals))
	for i, v := range vals {
		samples[i] = telemetry.Sample{ResourceID: ResourceID(t.Name), Metric: v.Metric, Timestamp: ts, Value: v.Value}
	}
	if err := c.out.WriteSamples(ctx, samples); err != nil {
		c.fail(t.Name, fmt.Errorf("write: %w", err))
		return
	}
	c.mu.Lock()
	c.status[t.Name] = Status{LastOK: ts}
	c.mu.Unlock()
}
