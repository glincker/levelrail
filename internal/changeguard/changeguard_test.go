package changeguard

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/configrev"
	"github.com/glincker/levelrail/internal/deploysafety"
)

func TestJudge(t *testing.T) {
	t.Parallel()
	applied := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cfg := deploysafety.BuiltinDefaults()
	change := Change{App: "web", AppliedAt: applied, Changes: []configrev.FieldChange{{Kind: configrev.KindEnv, Field: "A"}}}
	at := func(sec int, s Sample) Sample {
		s.At = applied.Add(time.Duration(sec) * time.Second)
		return s
	}
	healthy := Sample{Requests: 50}
	base := []Sample{at(-10, healthy)}
	window := int(cfg.WatchWindow / time.Second)
	full := func(s Sample) []Sample { return []Sample{at(10, s), at(20, s), at(window, s)} }

	tests := []struct {
		name          string
		before, after []Sample
		verdict       Verdict
		final         bool
		seconds       float64
	}{
		{"healthy window", base, full(healthy), VerdictOK, true, float64(window)},
		{"window open", base, []Sample{at(10, healthy)}, VerdictCannotTell, false, 10},
		{"oom", base, []Sample{at(10, Sample{OOMKilled: true})}, VerdictSuspect, true, 10},
		{"restarts add up", base, []Sample{at(10, Sample{Restarts: 1}), at(20, Sample{Restarts: 1})}, VerdictSuspect, true, 20},
		{"5xx rise", base, []Sample{at(10, Sample{Requests: 40, Errors5xx: 30})}, VerdictSuspect, true, 10},
		{"5xx below min requests", base, full(Sample{Requests: 2, Errors5xx: 2}), VerdictCannotTell, true, float64(window)},
		{"already erroring", []Sample{at(-10, Sample{Requests: 50, Errors5xx: 40})}, full(Sample{Requests: 50, Errors5xx: 40}), VerdictCannotTell, true, float64(window)},
		{"already crashing", []Sample{at(-10, Sample{Restarts: 3})}, full(Sample{Restarts: 3}), VerdictCannotTell, true, float64(window)},
		{"no baseline", nil, []Sample{at(10, Sample{OOMKilled: true})}, VerdictCannotTell, false, 10},
		{"no traffic no smoke", []Sample{at(-10, Sample{})}, full(Sample{}), VerdictCannotTell, true, float64(window)},
		{"smoke only", []Sample{at(-10, Sample{Smoke: SmokePassed})}, full(Sample{Smoke: SmokePassed}), VerdictOK, true, float64(window)},
		{"smoke keeps failing", []Sample{at(-10, Sample{Smoke: SmokePassed})}, full(Sample{Smoke: SmokeFailed}), VerdictSuspect, true, float64(window)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Judge(change, tt.before, tt.after, cfg)
			if got.Verdict != tt.verdict || got.Final != tt.final || got.Seconds != tt.seconds {
				t.Fatalf("got %+v, want %s final=%v seconds=%v", got, tt.verdict, tt.final, tt.seconds)
			}
		})
	}
}
