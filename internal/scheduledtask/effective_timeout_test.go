package scheduledtask

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestEffectiveTimeoutBackgroundHTTP(t *testing.T) {
	r := &Runner{}
	job := store.ScheduledTask{Mode: store.ScheduledTaskModeHTTP}
	if got := r.EffectiveTimeout(job, true); got != DefaultLimits().BackgroundTimeout {
		t.Fatalf("background timeout = %s", got)
	}
}
