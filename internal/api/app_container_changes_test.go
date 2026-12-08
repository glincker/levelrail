package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/containerdiff"
	"github.com/glincker/levelrail/internal/docker"
)

type fakeDiffLister struct {
	*fakeExecAppRuntime
}

func (fakeDiffLister) ContainerFileChanges(context.Context, string) ([]docker.FileChange, error) {
	return []docker.FileChange{{Path: "/app/miner", Kind: docker.FileAdded}, {Path: "/data/x", Kind: docker.FileAdded}}, nil
}

func (fakeDiffLister) StatContainerPath(context.Context, string, string) (docker.DiffStat, error) {
	return docker.DiffStat{Mode: 0o755}, nil
}

func (fakeDiffLister) ContainerLayout(context.Context, string) (docker.FilesystemLayout, error) {
	return docker.FilesystemLayout{MountTargets: []string{"/data"}}, nil
}

func getContainerChanges(t *testing.T, nodeID string) *httptest.ResponseRecorder {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db)
	name := seedContainersApp(t, db, nodeID)
	rt.containers = fakeDiffLister{&fakeExecAppRuntime{listByPrefixResult: []docker.ContainerState{
		{ID: "0123456789abcdef0123", Name: name, Running: true},
	}}}
	cookie := loginTestSession(t, rt, db)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/container-changes", ""))
	return rec
}

func TestAppContainerChanges_Local(t *testing.T) {
	t.Parallel()
	rec := getContainerChanges(t, "")
	var got appContainerChangesResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got.Suspicious != 1 || got.Status != changesSuspicious || len(got.Containers) != 1 || got.Containers[0].Entries[0].Path != "/app/miner" {
		t.Errorf("got = %+v", got)
	}
}

func TestAppContainerChanges_RemoteNodeUnsupported(t *testing.T) {
	t.Parallel()
	if rec := getContainerChanges(t, "node-b"); rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

type slowDiffer struct {
	fakeDiffLister
	diffs   *atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func (s slowDiffer) ContainerFileChanges(context.Context, string) ([]docker.FileChange, error) {
	if s.diffs.Add(1) == 1 {
		close(s.entered)
	}
	<-s.release
	return nil, nil
}

func TestAppContainerChanges_CollapsesConcurrentDiffs(t *testing.T) {
	t.Parallel()
	rt := NewRouter(discardLogger(), testBrand(), openTestDB(t))
	differ := slowDiffer{diffs: &atomic.Int32{}, entered: make(chan struct{}), release: make(chan struct{})}
	limits := containerdiff.Limits{MaxEntries: 1, MaxStats: 1, MaxChanges: 1}
	var wg sync.WaitGroup
	call := func() {
		defer wg.Done()
		if _, err := rt.sharedContainerReport(context.Background(), differ, "c1", limits, time.Now().Add(time.Minute)); err != nil {
			t.Error(err)
		}
	}
	wg.Add(1)
	go call()
	<-differ.entered
	wg.Add(4)
	for range 4 {
		go call()
	}
	time.Sleep(100 * time.Millisecond)
	close(differ.release)
	wg.Wait()
	if n := differ.diffs.Load(); n != 1 {
		t.Errorf("diffs = %d, want 1", n)
	}
}
