package telemetry

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSourceMapStore(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	lim := SourceMapLimits{Releases: 2, FilesPerRelease: 2}
	base := time.Unix(1000, 0)
	put := func(res, release, file string, at int) []string {
		t.Helper()
		pruned, err := db.PutSourceMap(ctx, res, release, file, []byte("m-"+release), lim, base.Add(time.Duration(at)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		return pruned
	}
	put("service:a", "r1", "app.js", 1)
	put("service:a", "r2", "app.js", 2)
	put("service:b", "r0", "app.js", 0)
	if pruned := put("service:a", "r3", "app.js", 3); !slices.Equal(pruned, []string{"r1"}) {
		t.Fatalf("pruned = %v, want [r1]", pruned)
	}
	put("service:a", "r3", "vendor.js", 4)
	put("service:a", "r3", "vendor.js", 5)
	if _, err := db.PutSourceMap(ctx, "service:a", "r3", "extra.js", []byte("x"), lim, base); !errors.Is(err, ErrSourceMapFiles) {
		t.Fatalf("err = %v, want ErrSourceMapFiles", err)
	}
	if data, ok, err := db.GetSourceMap(ctx, "service:a", "r2", "app.js"); err != nil || !ok || string(data) != "m-r2" {
		t.Fatalf("get = %q %v %v", data, ok, err)
	}
	if n, err := db.DeleteSourceMaps(ctx, "service:a", "r3"); err != nil || n != 2 {
		t.Fatalf("delete = %d %v", n, err)
	}
	if err := db.DeleteAllSourceMaps(ctx, "service:a"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.ListSourceMaps(ctx, "service:a", ""); err != nil || len(got) != 0 {
		t.Fatalf("list a = %v %v", got, err)
	}
	if got, err := db.ListSourceMaps(ctx, "service:b", ""); err != nil || len(got) != 1 {
		t.Fatalf("list b = %v %v", got, err)
	}
}

func TestSourceMapAppSpaceDropsOldestRelease(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "telemetry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	lim := SourceMapLimits{Releases: 10, FilesPerRelease: 10, AppBytes: 10}
	now := time.Now()
	for i, rel := range []string{"v1", "v2"} {
		if _, err := db.PutSourceMap(ctx, "service:a", rel, "a.js", []byte("123456"), lim, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListSourceMaps(ctx, "service:a", "")
	if err != nil || len(got) != 1 || got[0].Release != "v2" {
		t.Fatalf("maps = %v %v", got, err)
	}
	if _, err := db.PutSourceMap(ctx, "service:a", "v2", "b.js", []byte("123456"), lim, now); !errors.Is(err, ErrSourceMapSpace) {
		t.Fatalf("one release over budget = %v", err)
	}
}
