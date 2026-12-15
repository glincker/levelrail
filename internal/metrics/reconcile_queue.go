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
	name := prefix + "reconcile_queue_shed_total"
	_, err := fmt.Fprintf(w, "# HELP %s Keys shed from the reconcile queue under backpressure.\n# TYPE %s counter\n%s %d\n", name, name, name, s.ShedTotal)
	return err
}
