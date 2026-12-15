package metrics

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
)

func TestWriteReconcileQueue(t *testing.T) {
	var b bytes.Buffer
	err := WriteReconcileQueue(&b, "lr_", reconcile.QueueStats{
		Workers: 4, Depth: 3, InFlight: 1, OldestWait: 2500 * time.Millisecond, SlowPath: 1, ShedTotal: 7,
		Kinds: []reconcile.KindStats{{Kind: "mesh", Depth: 2, OldestWait: time.Second}, {Kind: "app", Depth: 1, InFlight: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "# HELP lr_reconcile_queue_workers Live reconcile queue workers.\n# TYPE lr_reconcile_queue_workers gauge\nlr_reconcile_queue_workers 4\n" +
		"# HELP lr_reconcile_queue_depth Keys waiting in the reconcile queue.\n# TYPE lr_reconcile_queue_depth gauge\nlr_reconcile_queue_depth 3\n" +
		"# HELP lr_reconcile_queue_in_flight Keys a reconcile worker is running now.\n# TYPE lr_reconcile_queue_in_flight gauge\nlr_reconcile_queue_in_flight 1\n" +
		"# HELP lr_reconcile_queue_oldest_wait_seconds Age of the oldest key waiting in the reconcile queue, seconds.\n# TYPE lr_reconcile_queue_oldest_wait_seconds gauge\nlr_reconcile_queue_oldest_wait_seconds 2.5\n" +
		"# HELP lr_reconcile_queue_slow_path Keys parked on the slow path after repeated failures.\n# TYPE lr_reconcile_queue_slow_path gauge\nlr_reconcile_queue_slow_path 1\n" +
		"# HELP lr_reconcile_queue_kind_depth Keys waiting in the reconcile queue, per kind.\n# TYPE lr_reconcile_queue_kind_depth gauge\nlr_reconcile_queue_kind_depth{kind=\"app\"} 1\nlr_reconcile_queue_kind_depth{kind=\"mesh\"} 2\n" +
		"# HELP lr_reconcile_queue_kind_in_flight Keys a reconcile worker is running now, per kind.\n# TYPE lr_reconcile_queue_kind_in_flight gauge\nlr_reconcile_queue_kind_in_flight{kind=\"app\"} 1\nlr_reconcile_queue_kind_in_flight{kind=\"mesh\"} 0\n" +
		"# HELP lr_reconcile_queue_kind_oldest_wait_seconds Age of the oldest waiting key, per kind, seconds.\n# TYPE lr_reconcile_queue_kind_oldest_wait_seconds gauge\nlr_reconcile_queue_kind_oldest_wait_seconds{kind=\"app\"} 0\nlr_reconcile_queue_kind_oldest_wait_seconds{kind=\"mesh\"} 1\n" +
		"# HELP lr_reconcile_queue_shed_total Keys shed from the reconcile queue under backpressure.\n# TYPE lr_reconcile_queue_shed_total counter\nlr_reconcile_queue_shed_total 7\n"
	if b.String() != want {
		t.Fatalf("got:\n%s", strings.ReplaceAll(b.String(), "\n", "\\n\n"))
	}
}
