package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fixit"
)

// stagePruner records which cleanup stages a caller reaches.
type stagePruner struct{ stages []string }

func (p *stagePruner) Prune(ctx context.Context, keep []string) docker.PruneResult {
	return p.PruneKeeping(ctx, docker.PruneKeep{Containers: keep})
}

func (p *stagePruner) PruneKeeping(context.Context, docker.PruneKeep) docker.PruneResult {
	p.stages = append(p.stages, "containers", "images", "volumes", "cache")
	return docker.PruneResult{}
}

func (p *stagePruner) PruneDanglingImagesKeeping(context.Context, []string) (docker.PruneImagesResult, error) {
	p.stages = append(p.stages, "images")
	return docker.PruneImagesResult{ReclaimedBytes: 1}, nil
}

func (p *stagePruner) PruneBuildCache(context.Context) (docker.PruneBuildCacheResult, error) {
	p.stages = append(p.stages, "cache")
	return docker.PruneBuildCacheResult{ReclaimedBytes: 2}, nil
}

// Without a janitor there is no volume opt-in to read, so neither fix may touch volumes or containers.
func TestReclaimFixesWithoutJanitorKeepVolumesAndContainers(t *testing.T) {
	t.Setenv("APP_FIXIT_DISK_FREE_PERCENT", "101")
	t.Setenv(envDoctorOrphanWarnBytes, "1")
	for _, id := range []string{"disk.reclaim", "docker.orphans.prune"} {
		t.Run(id, func(t *testing.T) {
			db := openTestDB(t)
			p := &stagePruner{}
			rt := NewRouter(discardLogger(), testBrand(), db, WithFixit(db), WithDockerPruner(p),
				WithDockerDiskUsager(&fakeDockerDiskUsager{usage: docker.DiskUsage{
					ContainersReclaimableBytes: 10, ImagesReclaimableBytes: 20, VolumesReclaimableBytes: 30, BuildCacheReclaimableBytes: 40,
				}}))
			rt.dataDir = t.TempDir()
			cookie := loginTestSession(t, rt, db)

			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/"+id+"/preview", "{}"))
			var view fixit.View
			if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("preview status %d, err %v: %s", rec.Code, err, rec.Body)
			}
			var sizes []int64
			for _, c := range view.Changes {
				sizes = append(sizes, c.Bytes)
			}
			if !slices.Equal(sizes, []int64{20, 40}) {
				t.Errorf("preview changes = %+v, want only images and build cache", view.Changes)
			}

			rec = httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/"+id+"/apply", "{}"))
			if rec.Code != http.StatusBadRequest || len(p.stages) != 0 {
				t.Fatalf("apply without confirm: status %d stages %v: %s", rec.Code, p.stages, rec.Body)
			}

			rec = httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/"+id+"/apply", `{"confirm":true}`))
			if rec.Code != http.StatusOK {
				t.Fatalf("apply status %d: %s", rec.Code, rec.Body)
			}
			if !slices.Equal(p.stages, []string{"images", "cache"}) {
				t.Errorf("stages = %v, want images and cache only", p.stages)
			}
		})
	}
}
