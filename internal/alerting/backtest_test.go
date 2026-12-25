package alerting

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

// storedSeries answers like the store: only samples inside the asked range.
type storedSeries []telemetry.Sample

func (s storedSeries) QueryMetrics(_ context.Context, _, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	var out []telemetry.Sample
	for _, p := range s {
		if p.Metric == metric && p.Timestamp.Unix() >= from.Unix() && p.Timestamp.Unix() <= to.Unix() {
			out = append(out, p)
		}
	}
	return out, nil
}

var backtestStart = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// tuningCPUSeries writes one reading every 15 seconds, leaving out negative values.
func tuningCPUSeries(metric string, values ...float64) storedSeries {
	var out storedSeries
	for i, v := range values {
		if v >= 0 {
			out = append(out, telemetry.Sample{ResourceID: "service:web", Metric: metric, Timestamp: backtestStart.Add(time.Duration(i) * 15 * time.Second), Value: v})
		}
	}
	return out
}

func repeat(v float64, n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func joined(parts ...[]float64) []float64 {
	var out []float64
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestReplayMatchesTheLiveEngine(t *testing.T) {
	// High, one good sample, high again, a gap with no data, then high to the end.
	values := joined(repeat(20, 10), repeat(95, 30), []float64{20, 20}, repeat(95, 30), repeat(-1, 20), repeat(99, 30))
	cases := []struct {
		name  string
		rule  func(*Rule)
		waits time.Duration
	}{
		{"held for two minutes", func(*Rule) {}, 2 * time.Minute},
		{"at once", func(*Rule) {}, 0},
		{"three readings in a row", func(r *Rule) { r.ConsecutiveFailures = 3 }, 0},
		{"memory", func(r *Rule) { r.Metric = memoryUsageMetric }, time.Minute},
		{"below", func(r *Rule) { r.Comparator, r.Threshold = LessThan, 50 }, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule := baseRule()
			rule.ForDuration = tc.waits
			tc.rule(&rule)
			source := tuningCPUSeries(rule.Metric, values...)
			end := backtestStart.Add(time.Duration(len(values)) * 15 * time.Second)
			series, err := LoadReplaySeries(context.Background(), source, rule, backtestStart, end)
			if err != nil {
				t.Fatal(err)
			}
			got := series.Replay(rule, RuleLimit(rule))

			noise := &NoiseControl{streaks: newStreakTracker(), cfg: NoiseConfig{ConsecutiveFailures: 1}}
			state, fired := rule, []time.Time{}
			for now := backtestStart; !now.After(end); now = now.Add(backtestTick) {
				next, err := EvaluateThreshold(context.Background(), source, state, now)
				if err != nil {
					t.Fatal(err)
				}
				next = noise.ApplyStreak(state, next, now)
				if next.Firing && !state.Firing {
					fired = append(fired, now)
				}
				state = next
			}
			if len(got) == 0 || len(got) != len(fired) {
				t.Fatalf("replay fired %d times, live engine %d", len(got), len(fired))
			}
			for i := range got {
				if !got[i].At.Equal(fired[i]) {
					t.Errorf("firing %d at %s, live engine at %s", i, got[i].At, fired[i])
				}
			}
			if last := got[len(got)-1]; state.Firing != (last.Until == nil) {
				t.Errorf("live engine firing = %t at the end, replay until = %v", state.Firing, last.Until)
			}
		})
	}
}

func TestReplayAveragedReadings(t *testing.T) {
	var source storedSeries
	for i := range 60 {
		value := 20.0
		if i >= 10 && i < 30 {
			value = 95
		}
		source = append(source, telemetry.Sample{Metric: "cpu_percent", Timestamp: backtestStart.Add(time.Duration(i) * time.Hour), Value: value, Count: 240})
	}
	rule := baseRule()
	series, err := LoadReplaySeries(context.Background(), source, rule, backtestStart, backtestStart.Add(60*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if series.Resolution != time.Hour {
		t.Fatalf("resolution = %s, want 1h", series.Resolution)
	}
	if got := series.Replay(rule, RuleLimit(rule)); len(got) != 1 {
		t.Fatalf("firings = %d, want 1: hourly points must not read as gaps", len(got))
	}
}

func TestReplayRefusesWhatIsNotStored(t *testing.T) {
	for name, change := range map[string]func(*Rule){
		"request signal": func(r *Rule) { r.Metric = MetricRequestP95Ms },
		"other kind":     func(r *Rule) { r.Kind = KindCrashloop },
		"built-in rule":  func(r *Rule) { r.ResourceID = DefaultRuleResource },
	} {
		rule := baseRule()
		change(&rule)
		if _, err := LoadReplaySeries(context.Background(), storedSeries{}, rule, backtestStart, backtestStart.Add(time.Hour)); !errors.Is(err, ErrNotReplayable) {
			t.Errorf("%s: error = %v, want ErrNotReplayable", name, err)
		}
	}
	series, err := LoadReplaySeries(context.Background(), storedSeries{}, baseRule(), backtestStart, backtestStart.Add(time.Hour))
	if err != nil || len(series.Points) != 0 || len(series.Replay(baseRule(), RuleLimit(baseRule()))) != 0 {
		t.Errorf("no data = %+v, %v, want an empty series that never fires", series, err)
	}
}

func TestSuggest(t *testing.T) {
	spike := joined(repeat(85, 14), repeat(20, 6))
	spikes := joined(spike, spike, spike, spike, spike, spike)
	policy := SuggestPolicy{MaxFirings: 1, KeepAfter: 30 * time.Minute}
	suggest := func(rule Rule, p SuggestPolicy, values []float64) (Suggestion, bool) {
		t.Helper()
		series, err := LoadReplaySeries(context.Background(), tuningCPUSeries(rule.Metric, values...), rule, backtestStart, backtestStart.Add(time.Duration(len(values))*15*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return series.Suggest(rule, p)
	}
	rule := baseRule()
	rule.ForDuration = 0

	got, ok := suggest(rule, policy, spikes)
	if !ok || got.Limit != (Limit{Threshold: 80, ForDuration: 5 * time.Minute}) || len(got.Now) != 6 || len(got.New) != 0 {
		t.Fatalf("short spikes = %+v, %t, want a five minute wait", got, ok)
	}
	long := joined(spikes, repeat(95, 160), repeat(20, 6))
	if got, ok = suggest(rule, policy, long); !ok || len(got.New) != 1 {
		t.Fatalf("spikes and one long firing = %+v, %t, want the long one kept", got, ok)
	}

	// With no wait allowed, only a higher limit is left, and it stays under the app's own.
	limitOnly := SuggestPolicy{MaxFirings: 1, KeepAfter: time.Minute, HighestLimit: 100}
	rule.ForDuration = 2 * time.Minute
	if _, ok = suggest(rule, limitOnly, spikes); ok {
		t.Error("firings longer than the keep time must block a higher limit")
	}
	limitOnly.KeepAfter = 2 * time.Minute
	if got, ok = suggest(rule, limitOnly, spikes); !ok || got.Limit.Threshold != 88 {
		t.Errorf("higher limit = %+v, %t, want 88", got.Limit, ok)
	}
	limitOnly.HighestLimit = 85
	if _, ok = suggest(rule, limitOnly, spikes); ok {
		t.Error("a limit above the highest allowed was suggested")
	}
	rule.Metric = "disk_write_bytes"
	if _, ok = suggest(rule, policy, spikes); ok {
		t.Error("a disk rule got a suggestion")
	}
}

// Seven days with 45 minutes of load each morning and a four minute spike every six hours.
func mixedTierStore(t *testing.T, minuteRetention time.Duration) (db *telemetry.DB, from, to time.Time) {
	t.Helper()
	ctx := context.Background()
	db, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	from = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to = from.Add(7 * 24 * time.Hour)
	cfg := telemetry.DefaultTierConfig()
	cfg.Lag, cfg.MaxBytes, cfg.MaxBucketsPerRun, cfg.MinuteRetention = 0, 0, 20000, minuteRetention
	db.Configure(cfg)
	db.SetClock(func() time.Time { return to })
	var rows []telemetry.Sample
	for at := from; at.Before(to); at = at.Add(15 * time.Second) {
		minute := at.Hour()*60 + at.Minute()
		value := 20.0
		if (minute >= 10*60+20 && minute < 11*60+5) || (at.Hour()%6 == 3 && at.Minute() < 4) {
			value = 95
		}
		rows = append(rows, telemetry.Sample{ResourceID: "service:web", Metric: "cpu_percent", Timestamp: at, Value: value})
	}
	if err := db.WriteSamples(ctx, rows); err != nil {
		t.Fatal(err)
	}
	// The last hours stay unaveraged, as on a live server.
	if _, err := db.Rollup(ctx, to.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	return db, from, to
}

func TestReplayKeepsLongFiringsOverAWeek(t *testing.T) {
	rule := baseRule()
	policy := SuggestPolicy{MaxFirings: 7, KeepAfter: 30 * time.Minute}

	db, from, to := mixedTierStore(t, 30*24*time.Hour)
	series, err := LoadReplaySeries(context.Background(), telemetry.NewLocalFederator(db), rule, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if series.Resolution != time.Minute {
		t.Errorf("resolution = %s, want one minute", series.Resolution)
	}
	got, ok := series.Suggest(rule, policy)
	if !ok || len(got.Now) != 35 || len(got.New) != 7 {
		t.Errorf("suggestion = %d to %d firings, %t, want 35 to the 7 long ones", len(got.Now), len(got.New), ok)
	}

	// Once only hourly averages are left of the first days, nothing can be promised.
	db, from, to = mixedTierStore(t, 48*time.Hour)
	series, err = LoadReplaySeries(context.Background(), telemetry.NewLocalFederator(db), rule, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if series.Resolution != time.Hour {
		t.Errorf("resolution = %s, want one hour", series.Resolution)
	}
	if got, ok := series.Suggest(rule, policy); ok {
		t.Errorf("suggested %+v from hourly averages", got.Limit)
	}
}

func TestSuggestKeepsFiringsThatWentSilent(t *testing.T) {
	rule := baseRule()
	rule.ForDuration = 0
	spike := joined(repeat(85, 14), repeat(20, 6))
	died := joined(spike, spike, spike, repeat(85, 8), repeat(-1, 30), repeat(20, 6))
	series, err := LoadReplaySeries(context.Background(), tuningCPUSeries(rule.Metric, died...), rule, backtestStart, backtestStart.Add(time.Duration(len(died))*15*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if now := series.Replay(rule, RuleLimit(rule)); len(now) != 4 || !now[3].Lost || now[0].Lost {
		t.Fatalf("firings = %+v, want only the last one ended by missing readings", now)
	}
	if got, ok := series.Suggest(rule, SuggestPolicy{MaxFirings: 1, KeepAfter: 30 * time.Minute}); ok {
		t.Errorf("suggested %+v, which drops the firing before the app went silent", got.Limit)
	}
}
