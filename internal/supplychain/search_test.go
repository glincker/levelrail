package supplychain

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const searchSBOM = `{"spdxVersion":"SPDX-2.3","packages":[{"SPDXID":"p1","name":"musl","versionInfo":"1.2"}]}`

type searchLive struct {
	fakeLive
	ints map[string]int
}

func (l searchLive) Int(_ context.Context, key string) int { return l.ints[key] }

func searchHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, nil)
	h.svc.deps.Search = h.sql
	return h
}

// seedRelease stores an app, a succeeded attempt and, when sbom is set, its record and document.
func seedRelease(t *testing.T, h *harness, a store.DeployAttempt, sbom string) {
	t.Helper()
	ctx := context.Background()
	if err := h.sql.db.SaveDesiredService(ctx, store.DesiredService{Name: a.ServiceName, Image: a.Image, Port: 3000}); err != nil {
		t.Fatal(err)
	}
	a.Status, a.Source = store.DeployAttemptStatusSucceeded, store.DeployAttemptSourceImage
	if err := h.sql.db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if sbom == "" {
		return
	}
	if err := h.svc.fs.Write(a.ServiceName, a.ID, []byte(sbom)); err != nil {
		t.Fatal(err)
	}
	if err := h.sql.SaveRecord(ctx, Record{AttemptID: a.ID, App: a.ServiceName, GeneratedAt: a.StartedAt}); err != nil {
		t.Fatal(err)
	}
}

func searchMusl(t *testing.T, h *harness) SearchResult {
	t.Helper()
	res, err := h.svc.Search(context.Background(), SearchQuery{Term: "musl"})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestSearch_RolledBackAppsUseTheSourceRecord(t *testing.T) {
	h := searchHarness(t)
	ctx := context.Background()
	t0 := h.now
	seedRelease(t, h, store.DeployAttempt{ID: "dep_d1", ServiceName: "bydigest", Image: "reg/x:1", ImageDigest: "sha256:aaa", StartedAt: t0}, searchSBOM)
	seedRelease(t, h, store.DeployAttempt{ID: "dep_d2", ServiceName: "bydigest", Image: "reg/x:1@sha256:aaa", StartedAt: t0.Add(time.Hour)}, "")
	seedRelease(t, h, store.DeployAttempt{ID: "dep_p1", ServiceName: "bypin", Image: "local:latest", StartedAt: t0}, searchSBOM)
	seedRelease(t, h, store.DeployAttempt{ID: "dep_p2", ServiceName: "bypin", Image: "pin/bypin:dep_p1", StartedAt: t0.Add(time.Hour)}, "")
	if err := h.sql.db.SaveRollbackPin(ctx, store.RollbackPin{ServiceName: "bypin", DeployAttemptID: "dep_p1", Image: "local:latest", ImageID: "sha256:bbb", PinRef: "pin/bypin:dep_p1"}); err != nil {
		t.Fatal(err)
	}
	res := searchMusl(t, h)
	if len(res.Matches) != 2 || res.Coverage.SearchedApps != 2 || res.Matches[0].DeploymentID != "dep_d2" {
		t.Fatalf("result = %+v", res)
	}
}

func TestSearch_CorruptSBOMDoesNotStarveOthersAndIndexFollowsRecords(t *testing.T) {
	h := searchHarness(t)
	ctx := context.Background()
	h.svc.deps.Live = searchLive{ints: map[string]int{
		runtimesettings.KeySCSearchBackfill: 1, runtimesettings.KeySCSearchMaxResults: 10,
		runtimesettings.KeySCSearchIndexMaxEntries: 100, runtimesettings.KeySCSearchIndexKeep: 3,
	}}
	seedRelease(t, h, store.DeployAttempt{ID: "dep_bad", ServiceName: "abad", Image: "a:1", StartedAt: h.now}, "{not json")
	seedRelease(t, h, store.DeployAttempt{ID: "dep_ok", ServiceName: "bok", Image: "b:1", StartedAt: h.now}, searchSBOM)
	searchMusl(t, h)
	res := searchMusl(t, h)
	if len(res.Matches) != 1 || len(res.Coverage.Unsearched) != 1 || res.Coverage.Unsearched[0].Reason != UnsearchedUnindexable {
		t.Fatalf("result = %+v", res)
	}

	// A stale clean record must not replace the findings of a newer scan.
	older, newer := h.now, h.now.Add(time.Minute)
	if err := h.sql.SaveRecord(ctx, Record{AttemptID: "dep_ok", App: "bok", ScanStatus: ScanOK, ScannedAt: newer, Scan: &ScanSummary{Counts: Counts{Critical: 1}}}); err != nil {
		t.Fatal(err)
	}
	hit := []Vuln{{ID: "CVE-1", Package: "musl", Severity: SeverityCritical}}
	if err := h.svc.indexFindings(ctx, "bok", "dep_ok", newer, &ScanSummary{All: hit}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.indexFindings(ctx, "bok", "dep_ok", older, &ScanSummary{All: []Vuln{}}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.indexFindings(ctx, "bok", "dep_ok", newer, &ScanSummary{Counts: Counts{Critical: 1}}); err != nil {
		t.Fatal(err)
	}
	found, err := h.sql.FindAdvisory(ctx, []string{"dep_ok"}, "CVE-1", "", 5)
	if err != nil || len(found) != 1 {
		t.Fatalf("findings = %+v (%v)", found, err)
	}

	if err := h.sql.db.DeleteDeployAttempts(ctx, []string{"dep_ok"}); err != nil {
		t.Fatal(err)
	}
	if err := h.sql.IndexPackages(ctx, "bok", "dep_ok", []Package{{Name: "musl"}}, false); err != nil {
		t.Fatal(err)
	}
	states, err := h.sql.IndexStates(ctx, []string{"dep_ok"})
	rows, ferr := h.sql.FindPackages(ctx, []string{"dep_ok"}, "musl", "", 5)
	if err != nil || ferr != nil || len(states) != 0 || len(rows) != 0 {
		t.Fatalf("index left behind: %+v %+v (%v %v)", states, rows, err, ferr)
	}
}

func TestSearch_HeldBuildIsNotTheServedRelease(t *testing.T) {
	h := searchHarness(t)
	ctx := context.Background()
	seedRelease(t, h, store.DeployAttempt{ID: "dep_live", ServiceName: "locked", Image: "reg/locked:1", StartedAt: h.now}, searchSBOM)
	held := store.DeployAttempt{ID: "dep_held", ServiceName: "locked", Image: "reg/locked:2", StartedAt: h.now.Add(time.Hour),
		Status: store.DeployAttemptStatusSucceeded, Source: store.DeployAttemptSourceImage}
	if err := h.sql.db.SaveDeployAttempt(ctx, held); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.fs.Write("locked", "dep_held", []byte(`{"spdxVersion":"SPDX-2.3","packages":[{"SPDXID":"p1","name":"zlib","versionInfo":"1"}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := h.sql.SaveRecord(ctx, Record{AttemptID: "dep_held", App: "locked", GeneratedAt: held.StartedAt}); err != nil {
		t.Fatal(err)
	}
	if err := h.sql.db.SaveHeldBuild(ctx, "dep_held", store.DesiredService{Name: "locked", Image: held.Image, Port: 3000}, held.StartedAt); err != nil {
		t.Fatal(err)
	}
	res := searchMusl(t, h)
	if len(res.Matches) != 1 || res.Matches[0].DeploymentID != "dep_live" {
		t.Fatalf("result = %+v", res)
	}
}
