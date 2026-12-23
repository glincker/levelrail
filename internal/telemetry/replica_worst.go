package telemetry

import (
	"context"
	"sort"
	"time"
)

// MaxReplicaSeries is the most replica slots ever stored, the upper bound of the cap setting.
const MaxReplicaSeries = 50

// WorstReplica is a series raised to the busiest replica's reading at each point.
type WorstReplica struct {
	Samples []Sample
	// Latest and Peak name the slot behind the newest and the highest point, nil without per replica data there.
	Latest, Peak *int
}

// QueryWorstReplica lifts the app wide series to the highest of its replica series.
// An app with one replica stores none, so its series comes back unchanged.
func QueryWorstReplica(ctx context.Context, src MetricsQuerier, resourceID, metric string, slots int, from, to time.Time) (WorstReplica, error) {
	slots = min(slots, MaxReplicaSeries)
	names := []string{metric}
	slotOf := map[string]int{}
	for i := range slots {
		name := ReplicaMetric(metric, i)
		names, slotOf[name] = append(names, name), i
	}
	var all []Sample
	var err error
	if many, ok := src.(ManyMetricsQuerier); ok {
		all, err = many.QueryMetricsMany(ctx, []string{resourceID}, names, from, to)
	} else {
		for _, name := range names {
			ss, qerr := src.QueryMetrics(ctx, resourceID, name, from, to)
			if qerr != nil {
				err = qerr
			}
			for _, s := range ss {
				s.Metric = name
				all = append(all, s)
			}
		}
	}

	var base, replicas []Sample
	for _, s := range all {
		if _, ok := slotOf[s.Metric]; ok {
			replicas = append(replicas, s)
		} else {
			base = append(base, s)
		}
	}
	sort.SliceStable(base, func(i, j int) bool { return base[i].Timestamp.Before(base[j].Timestamp) })
	if len(replicas) == 0 {
		return WorstReplica{Samples: base}, err
	}

	type point struct {
		value float64
		slot  int
	}
	worst := map[int64]point{}
	for _, s := range replicas {
		ts, slot := s.Timestamp.Unix(), slotOf[s.Metric]
		if p, ok := worst[ts]; !ok || s.Value > p.value || (s.Value == p.value && slot < p.slot) {
			worst[ts] = point{s.Value, slot}
		}
	}
	out := WorstReplica{Samples: base}
	peak := 0.0
	for i := range out.Samples {
		p, ok := worst[out.Samples[i].Timestamp.Unix()]
		out.Latest = nil
		if !ok {
			continue
		}
		out.Samples[i].Value = max(out.Samples[i].Value, p.value)
		slot := p.slot
		out.Latest = &slot
		if out.Peak == nil || p.value > peak {
			out.Peak, peak = &slot, p.value
		}
	}
	return out, err
}
