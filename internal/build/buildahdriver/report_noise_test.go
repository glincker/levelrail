package buildahdriver

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
)

func TestTailDropsCapabilityNoiseAndLeadsWithFailingStep(t *testing.T) {
	var raw []string
	r := newReporter(func(ev build.ProgressEvent) {
		if ev.Log != "" {
			raw = append(raw, ev.Log)
		}
	})
	r.line("STEP 2/2: RUN exit 7", "stdout")
	for i := 0; i < 11; i++ {
		r.line("level=warning msg=\"can't raise ambient capability CAP_NET_ADMIN\"", "stderr")
	}
	r.line("error building at STEP \"RUN exit 7\": exit status 7", "stderr")
	tail := r.tail()
	if strings.Contains(tail, "ambient capability") {
		t.Fatalf("noise in summary: %s", tail)
	}
	if !strings.HasPrefix(tail, "error building at STEP") {
		t.Fatalf("cause not first: %s", tail)
	}
	if len(raw) != 13 {
		t.Fatalf("raw log must stay intact, got %d lines", len(raw))
	}
}
