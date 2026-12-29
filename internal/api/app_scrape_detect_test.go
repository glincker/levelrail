package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDetectCandidates(t *testing.T) {
	got := detectCandidates(3000, []int{9100, 3000, 0, 70000, 9200, 9300}, 3)
	if !slices.Equal(got, []int{3000, 9100, 9200}) {
		t.Fatalf("candidates = %v", got)
	}
	if got := detectCandidates(0, nil, 3); len(got) != 0 {
		t.Fatalf("no ports = %v", got)
	}
}

func TestFirstMetricsPort(t *testing.T) {
	port, tried := firstMetricsPort(context.Background(), []int{1, 2, 3}, func(_ context.Context, p int) bool { return p == 2 })
	if port != 2 || !slices.Equal(tried, []int{1, 2}) {
		t.Fatalf("port = %d tried = %v", port, tried)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if port, tried := firstMetricsPort(ctx, []int{1}, func(context.Context, int) bool { return true }); port != 0 || len(tried) != 0 {
		t.Fatalf("cancelled: port = %d tried = %v", port, tried)
	}
}

func TestDetectScrapeTargetWithoutContainer(t *testing.T) {
	f := newTeamFixture(t)
	if f.rt.runtimeSettings == nil {
		t.Skip("fixture has no runtime settings")
	}
	f.rt.containers = nil
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/"+appA+"/scrape-target/detect", nil)
	req.SetPathValue("name", appA)
	w := httptest.NewRecorder()
	f.rt.handleDetectScrapeTarget(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"reason":"not_running"`) {
		t.Fatalf("detect = %d %s", w.Code, w.Body.String())
	}
	if _, err := f.rt.appMetricsDB().GetAppMetricsTarget(context.Background(), appA); !errors.Is(err, store.ErrAppMetricsTargetNotFound) {
		t.Fatalf("target saved without a container: %v", err)
	}
}

func TestDetectScrapeTargetConflicts(t *testing.T) {
	f := newTeamFixture(t)
	if f.rt.runtimeSettings == nil {
		t.Skip("fixture has no runtime settings")
	}
	f.rt.containers = nil
	call := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/"+appA+"/scrape-target/detect"+query, nil)
		req.SetPathValue("name", appA)
		w := httptest.NewRecorder()
		f.rt.handleDetectScrapeTarget(w, req)
		return w
	}
	db := f.rt.appMetricsDB()
	set := store.AppMetricsTarget{App: appA, Port: 9999, Path: "/custom"}
	if err := db.SetAppMetricsTarget(context.Background(), set); err != nil {
		t.Fatal(err)
	}
	if w := call(""); w.Code != http.StatusConflict {
		t.Fatalf("existing target = %d %s", w.Code, w.Body.String())
	}
	if w := call("?replace=true"); w.Code != http.StatusOK {
		t.Fatalf("replace = %d %s", w.Code, w.Body.String())
	}
	if got, err := db.GetAppMetricsTarget(context.Background(), appA); err != nil || got.Port != 9999 || got.Path != "/custom" {
		t.Fatalf("target changed without a find: %+v %v", got, err)
	}
	key := detectRunKey{rt: f.rt, app: appA}
	detectRunning.Store(key, true)
	defer detectRunning.Delete(key)
	if w := call("?replace=true"); w.Code != http.StatusConflict {
		t.Fatalf("second run = %d %s", w.Code, w.Body.String())
	}
}

func TestDetectMaxPortsCeiling(t *testing.T) {
	t.Setenv(envAppMetricsDetectMaxPorts, "100000")
	if got := detectMaxPorts(); got != ceilingDetectMaxPorts {
		t.Fatalf("max ports = %d", got)
	}
}
