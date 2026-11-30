package docker

import (
	"context"
	"testing"
	"time"
)

type fakeCacheSource struct {
	recs   []BuildCacheRecord
	pruned time.Duration
}

func (f *fakeCacheSource) BuildCacheRecords(context.Context) ([]BuildCacheRecord, error) {
	return f.recs, nil
}

func (f *fakeCacheSource) PruneBuildCacheOlderThan(_ context.Context, d time.Duration) (PruneBuildCacheResult, error) {
	f.pruned = d
	return PruneBuildCacheResult{Removed: []string{"x"}, ReclaimedBytes: 7}, nil
}

func TestExtraBuildCacheSourceMerges(t *testing.T) {
	c := &Client{}
	src := &fakeCacheSource{recs: []BuildCacheRecord{{ID: "bh1", SizeBytes: 5}}}
	c.SetBuildCacheSource(src)
	recs, err := c.extraRecords(context.Background())
	if err != nil || len(recs) != 1 || recs[0].ID != "bh1" {
		t.Fatalf("extra records not returned: %v %v", recs, err)
	}
	res, err := c.extraPrune(context.Background(), time.Hour)
	if err != nil || res.ReclaimedBytes != 7 || src.pruned != time.Hour {
		t.Fatalf("extra prune not run: %+v %v", res, err)
	}
}

func TestNoExtraBuildCacheSourceIsEmpty(t *testing.T) {
	c := &Client{}
	recs, err := c.extraRecords(context.Background())
	if err != nil || len(recs) != 0 {
		t.Fatalf("want none, got %v %v", recs, err)
	}
}
