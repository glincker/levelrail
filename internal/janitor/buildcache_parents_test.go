package janitor

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

func TestDropRecordsKeptChildrenNeed(t *testing.T) {
	t.Parallel()
	old := time.Now().Add(-48 * time.Hour)
	now := time.Now()
	recs := []docker.BuildCacheRecord{
		{ID: "idle-leaf", LastUsedAt: old},
		{ID: "idle-parent", LastUsedAt: old},
		{ID: "idle-grandparent", LastUsedAt: old},
		{ID: "busy-child", InUse: true, LastUsedAt: old, Parents: []string{"idle-parent"}},
		{ID: "idle-child", LastUsedAt: old, Parents: []string{"idle-grandparent"}},
		{ID: "shared", Shared: true, LastUsedAt: old},
		{ID: "fresh-child", LastUsedAt: now, Parents: []string{"idle-leaf"}},
	}
	plan, shared := splitSharedRecords(docker.PlanBuildCachePrune(recs, 24*time.Hour, now))
	plan = dropRecordsKeptChildrenNeed(recs, plan)
	got := map[string]bool{}
	for _, r := range plan {
		got[r.ID] = true
	}
	// Parents of a kept child stay; only the idle chain with no kept child goes.
	if len(got) != 2 || !got["idle-grandparent"] || !got["idle-child"] {
		t.Fatalf("plan = %v (shared %d)", got, len(shared))
	}
}
