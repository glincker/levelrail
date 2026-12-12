package janitor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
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

// The daemon spells the key " Parents" with a leading space; this drives that raw
// payload through the real client decode and the dry-run preview.
func TestPreviewExcludesParentOfKeptChildFromSpacedKey(t *testing.T) {
	old := time.Now().Add(-30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	recent := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	body := fmt.Sprintf(`{"BuildCache":[`+
		`{"ID":"parent","Type":"regular","Size":100,"LastUsedAt":%q},`+
		`{"ID":"kept-child","Type":"regular","Size":10,"LastUsedAt":%q," Parents":["parent"]},`+
		`{"ID":"loose","Type":"regular","Size":50,"LastUsedAt":%q}]}`, old, recent, old)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("API-Version", "1.45")
		if strings.HasSuffix(r.URL.Path, "/system/df") {
			_, _ = w.Write([]byte(body))
			return
		}
		_, _ = w.Write([]byte("OK"))
	}))
	defer srv.Close()
	cli, err := docker.NewClient(docker.WithHost("tcp://" + strings.TrimPrefix(srv.URL, "http://")))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cli.Close() }()

	fs := &fakeStore{quarantine: map[string]store.JanitorQuarantine{}}
	now := time.Now()
	var removed []string
	e := newEngine(fs, &fakeDocker{}, 90, nil, &now, &removed)
	e.Docker = realCacheDocker{fakeDocker: &fakeDocker{}, cli: cli}
	rep, err := e.Run(context.Background(), Options{Trigger: TriggerManual, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	items := stage(t, rep, StageBuildCache).Items
	if len(items) != 1 || items[0].Name != "up to 1 cache records" || items[0].SizeBytes != 50 {
		t.Fatalf("items = %+v", items)
	}
}

type realCacheDocker struct {
	*fakeDocker
	cli *docker.Client
}

func (d realCacheDocker) BuildCacheRecords(ctx context.Context) ([]docker.BuildCacheRecord, error) {
	return d.cli.BuildCacheRecords(ctx)
}
