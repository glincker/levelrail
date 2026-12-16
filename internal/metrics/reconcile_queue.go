package metrics

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ReconcileQueue and ReconcileKind mirror the reconcile queue stats so metrics
// does not depend on the reconcile package.
type ReconcileQueue struct {
	Workers, Depth, InFlight, SlowPath int
	OldestWait                         time.Duration
	ShedTotal                          int64
	Kinds                              []ReconcileKind
}

// ReconcileKind is one kind row of ReconcileQueue.
type ReconcileKind struct {
	Kind            string
	Depth, InFlight int
	OldestWait      time.Duration
	Retries         int64
	Dropped         int64
	Parked          int
	// DurationBounds are seconds; DurationCounts has one more slot (+Inf), not cumulative.
	DurationBounds []float64
	DurationCounts []int64
	DurationCount  int64
	DurationSum    float64
}

// WriteReconcileQueue renders the reconcile work queue in the Prometheus text
// format, with kinds sorted so scrapes are stable. The prefix is the caller's.
func WriteReconcileQueue(w io.Writer, prefix string, s ReconcileQueue) error {
	// ref: 8be5d5fc2573
	type series struct{ name, typ, help, value string }
	g := func(name, help string, v float64) series {
		return series{prefix + "reconcile_queue_" + name, "gauge", help, strconv.FormatFloat(v, 'f', -1, 64)}
	}
	for _, x := range []series{
		g("workers", "Live reconcile queue workers.", float64(s.Workers)),
		g("depth", "Keys waiting in the reconcile queue.", float64(s.Depth)),
		g("in_flight", "Keys a reconcile worker is running now.", float64(s.InFlight)),
		g("oldest_wait_seconds", "Age of the oldest key waiting in the reconcile queue, seconds.", s.OldestWait.Seconds()),
		g("slow_path", "Keys parked on the slow path after repeated failures.", float64(s.SlowPath)),
	} {
		if _, err := fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n%s %s\n", x.name, x.help, x.name, x.typ, x.name, x.value); err != nil {
			return err
		}
	}
	kinds := append([]ReconcileKind(nil), s.Kinds...)
	sort.Slice(kinds, func(i, j int) bool { return kinds[i].Kind < kinds[j].Kind })
	esc := strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`)
	per := []struct {
		name, help string
		val        func(ReconcileKind) float64
	}{
		{"kind_depth", "Keys waiting in the reconcile queue, per kind.", func(k ReconcileKind) float64 { return float64(k.Depth) }},
		{"kind_in_flight", "Keys a reconcile worker is running now, per kind.", func(k ReconcileKind) float64 { return float64(k.InFlight) }},
		{"kind_oldest_wait_seconds", "Age of the oldest waiting key, per kind, seconds.", func(k ReconcileKind) float64 { return k.OldestWait.Seconds() }},
	}
	for _, p := range per {
		name := prefix + "reconcile_queue_" + p.name
		if _, err := fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, p.help, name); err != nil {
			return err
		}
		for _, k := range kinds {
			if _, err := fmt.Fprintf(w, "%s{kind=\"%s\"} %s\n", name, esc.Replace(k.Kind), strconv.FormatFloat(p.val(k), 'f', -1, 64)); err != nil {
				return err
			}
		}
	}
	// The retry series appear once the engine reports per-kind run data.
	if slicesAnyRetry(kinds) {
		if err := writeKindRetry(w, prefix, kinds, esc); err != nil {
			return err
		}
	}
	name := prefix + "reconcile_queue_shed_total"
	_, err := fmt.Fprintf(w, "# HELP %s Keys shed from the reconcile queue under backpressure.\n# TYPE %s counter\n%s %d\n", name, name, name, s.ShedTotal)
	return err
}

// writeKindRetry renders the per-kind retry counters, parked gauge and the
// duration histogram; the only label is kind.
func writeKindRetry(w io.Writer, prefix string, kinds []ReconcileKind, esc *strings.Replacer) error {
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	rows := []struct {
		name, help, typ string
		val             func(ReconcileKind) float64
	}{
		{"kind_retries_total", "Retries of failed reconciles, per kind.", "counter", func(k ReconcileKind) float64 { return float64(k.Retries) }},
		{"kind_dropped_total", "Failed reconciles parked after their retry budget ran out, per kind.", "counter", func(k ReconcileKind) float64 { return float64(k.Dropped) }},
		{"kind_parked", "Keys parked until the next full resync, per kind.", "gauge", func(k ReconcileKind) float64 { return float64(k.Parked) }},
	}
	for _, r := range rows {
		name := prefix + "reconcile_queue_" + r.name
		if _, err := fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", name, r.help, name, r.typ); err != nil {
			return err
		}
		for _, k := range kinds {
			if _, err := fmt.Fprintf(w, "%s{kind=\"%s\"} %s\n", name, esc.Replace(k.Kind), f(r.val(k))); err != nil {
				return err
			}
		}
	}
	name := prefix + "reconcile_duration_seconds"
	if _, err := fmt.Fprintf(w, "# HELP %s Reconcile run duration, per kind, seconds.\n# TYPE %s histogram\n", name, name); err != nil {
		return err
	}
	for _, k := range kinds {
		if len(k.DurationCounts) != len(k.DurationBounds)+1 {
			continue
		}
		kind := esc.Replace(k.Kind)
		var cum int64
		for i, b := range k.DurationBounds {
			cum += k.DurationCounts[i]
			if _, err := fmt.Fprintf(w, "%s_bucket{kind=\"%s\",le=\"%s\"} %d\n", name, kind, f(b), cum); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "%s_bucket{kind=\"%s\",le=\"+Inf\"} %d\n%s_sum{kind=\"%s\"} %s\n%s_count{kind=\"%s\"} %d\n",
			name, kind, k.DurationCount, name, kind, f(k.DurationSum), name, kind, k.DurationCount); err != nil {
			return err
		}
	}
	return nil
}

func slicesAnyRetry(kinds []ReconcileKind) bool {
	for _, k := range kinds {
		if len(k.DurationCounts) > 0 {
			return true
		}
	}
	return false
}
