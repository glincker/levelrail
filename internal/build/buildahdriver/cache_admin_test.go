package buildahdriver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

const (
	idOld     = "aaaaaaaaaaaa"
	idNew     = "bbbbbbbbbbbb"
	idForeign = "ffffffffffff"
)

// fakeBuildah stands in for buildah: an unfiltered list, a label-filtered list, a per-id label recheck, and an rmi log.
func fakeBuildah(t *testing.T, allJSON, labeledJSON string, recheck ...string) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("all.json", allJSON)
	write("labeled.json", labeledJSON)
	for _, id := range recheck {
		write("labeled-"+id+".json", fmt.Sprintf(`[{"id":%q}]`, id))
	}
	script := fmt.Sprintf(`#!/bin/sh
d=%q
case "$1" in
images)
  case "$*" in
  *id=*) id=$(echo "$*" | sed 's/.*id=\([^ ]*\).*/\1/'); if [ -f "$d/labeled-$id.json" ]; then cat "$d/labeled-$id.json"; else echo '[]'; fi ;;
  *label=*) cat "$d/labeled.json" ;;
  *) cat "$d/all.json" ;;
  esac ;;
rmi) shift; echo "$@" >> %q ;;
esac
`, dir, log)
	bin = filepath.Join(dir, "buildah")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil { //nolint:gosec // test fixture script
		t.Fatal(err)
	}
	return bin, log
}

func entry(id string, created time.Time, size string) string {
	return fmt.Sprintf(`{"id":%q,"names":["localhost/app:%s"],"size":%q,"createdatraw":%q}`, id, id, size, created.Format(time.RFC3339Nano))
}

func ownedFixture(now time.Time) (all, labeled string) {
	old := entry(idOld, now.Add(-10*24*time.Hour), "2.5 MB")
	fresh := entry(idNew, now.Add(-time.Hour), "1 KB")
	foreign := entry(idForeign, now.Add(-90*24*time.Hour), "900 MB")
	return "[" + old + "," + fresh + "," + foreign + "]", "[" + old + "," + fresh + "]"
}

func readLog(t *testing.T, log string) string {
	t.Helper()
	raw, _ := os.ReadFile(log) //nolint:gosec // test temp file
	return string(raw)
}

func TestCacheAdminListsOnlyLabeledImages(t *testing.T) {
	all, labeled := ownedFixture(time.Now())
	bin, _ := fakeBuildah(t, all, labeled)
	d := &Driver{cfg: Config{Binary: bin}}
	recs, err := d.BuildCacheRecords(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("want the 2 owned images, got %d: %+v", len(recs), recs)
	}
	for _, r := range recs {
		if r.ID == idForeign {
			t.Fatal("an image Levelrail did not build was reported as cache")
		}
		if r.Engine != "buildah" {
			t.Fatalf("record engine %q, want buildah", r.Engine)
		}
	}
}

func TestCacheAdminPrunesOnlyOwnedImagesOlderThanCutoff(t *testing.T) {
	all, labeled := ownedFixture(time.Now())
	bin, log := fakeBuildah(t, all, labeled, idOld, idNew)
	d := &Driver{cfg: Config{Binary: bin}}
	res, err := d.PruneBuildCacheOlderThan(context.Background(), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != idOld {
		t.Fatalf("want only the old owned image removed, got %v", res.Removed)
	}
	if res.ReclaimedBytes != 2_500_000 {
		t.Fatalf("reclaimed %d, want owned bytes only", res.ReclaimedBytes)
	}
	if got := readLog(t, log); strings.TrimSpace(got) != "-- "+idOld {
		t.Fatalf("rmi calls wrong: %q", got)
	}
}

func TestCacheAdminRechecksLabelBeforeEachRemoval(t *testing.T) {
	all, labeled := ownedFixture(time.Now())
	bin, log := fakeBuildah(t, all, labeled) // no recheck answers: the label is gone by rmi time
	d := &Driver{cfg: Config{Binary: bin}}
	res, err := d.PruneBuildCacheOlderThan(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 0 || readLog(t, log) != "" {
		t.Fatalf("an image whose label did not re-verify was removed: %v %q", res.Removed, readLog(t, log))
	}
}

func TestCacheAdminRefusesMalformedImageIDs(t *testing.T) {
	old := time.Now().Add(-10 * 24 * time.Hour)
	labeled := "[" + entry("--all", old, "1 MB") + "," + entry("ZZZ", old, "1 MB") + "," + entry("abc", old, "1 MB") + "]"
	bin, log := fakeBuildah(t, labeled, labeled, "--all", "ZZZ", "abc")
	d := &Driver{cfg: Config{Binary: bin}}
	res, err := d.PruneBuildCacheOlderThan(context.Background(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 0 || readLog(t, log) != "" {
		t.Fatalf("malformed ids reached rmi: %v %q", res.Removed, readLog(t, log))
	}
}

func TestCacheAdminNeverTreatsUnknownCreatedTimeAsOld(t *testing.T) {
	old := time.Now().Add(-10 * 24 * time.Hour).Unix()
	body := fmt.Sprintf(`[
 {"id":%q,"names":["a"],"size":"1 MB","createdatraw":"garbage","created":%d},
 {"id":%q,"names":["b"],"size":"1 MB","createdatraw":"garbage"}
]`, idOld, old, idNew)
	bin, log := fakeBuildah(t, body, body, idOld, idNew)
	d := &Driver{cfg: Config{Binary: bin}}
	recs, err := d.BuildCacheRecords(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || recs[0].ID != idOld || recs[0].CreatedAt.IsZero() {
		t.Fatalf("want only the integer-dated record, got %+v", recs)
	}
	res, err := d.PruneBuildCacheOlderThan(context.Background(), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 1 || res.Removed[0] != idOld || strings.Contains(readLog(t, log), idNew) {
		t.Fatalf("unknown-age image must be skipped, removed %v", res.Removed)
	}
}

func TestCacheAdminBailsWhileABuildHoldsTheLock(t *testing.T) {
	all, labeled := ownedFixture(time.Now())
	bin, log := fakeBuildah(t, all, labeled, idOld, idNew)
	d := &Driver{cfg: Config{Binary: bin}}
	d.mu.RLock()
	res, err := d.PruneBuildCacheOlderThan(context.Background(), time.Hour)
	d.mu.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Removed) != 0 || !strings.Contains(res.Skipped, "build in progress") {
		t.Fatalf("want a build in progress result, got %+v", res)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("rmi must not run while a build is active")
	}
}

func TestBuildArgvLabelsEveryBuild(t *testing.T) {
	argv, err := buildArgv(build.Request{ContextDir: "/ctx", Tag: "app:1"}, "/ctx/Dockerfile", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(argv, " "), "--label "+ownerLabel+"=true") {
		t.Fatalf("build argv lacks the ownership label: %v", argv)
	}
}
