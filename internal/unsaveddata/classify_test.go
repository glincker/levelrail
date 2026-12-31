package unsaveddata

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"time"
)

type fakeReader struct {
	stats   map[string]Stat
	volumes map[string]VolumeListing
}

func (f fakeReader) Stat(_ context.Context, p string) (Stat, error) {
	st, ok := f.stats[p]
	if !ok {
		return Stat{Mode: fs.ModeDir | 0o755}, nil
	}
	return st, nil
}

func (f fakeReader) ListVolume(_ context.Context, p string) (VolumeListing, error) {
	l, ok := f.volumes[p]
	if !ok {
		return VolumeListing{}, errors.New("not readable")
	}
	return l, nil
}

func TestAnalyze(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	later := start.Add(24 * time.Hour)
	file := func(size int64, at time.Time) Stat { return Stat{Mode: 0o644, Size: size, ModTime: at} }
	add := func(paths ...string) (out []Change) {
		for _, p := range paths {
			out = append(out, Change{Path: p, Kind: KindAdded})
		}
		return out
	}
	type want struct {
		path, reason, blocked string
		files                 int
		bytes                 int64
	}
	cases := []struct {
		name      string
		c         Container
		r         fakeReader
		want      []want
		other     int
		aside     int
		unchecked int
	}{
		{
			name: "ghost image volume without a named volume",
			c:    Container{WorkingDir: "/var/lib/ghost", Mounts: []Mount{{Path: "/var/lib/ghost/content", Anonymous: true}}},
			r: fakeReader{volumes: map[string]VolumeListing{"/var/lib/ghost/content": {Complete: true, Files: []File{
				{Path: "/var/lib/ghost/content/themes/casper/index.hbs", Size: 9, ModTime: start.Add(-time.Hour)},
				{Path: "/var/lib/ghost/content/data/ghost.db", Size: 100, ModTime: later},
				{Path: "/var/lib/ghost/content/images/a.png", Size: 50, ModTime: later},
				{Path: "/var/lib/ghost/content/logs/x.log", Size: 7, ModTime: later},
			}}}},
			want: []want{{"/var/lib/ghost/content", ReasonSQLite, "", 2, 150}},
		},
		{
			name: "sqlite in a new folder below the code, written while starting",
			c:    Container{WorkingDir: "/app", Changes: add("/app/data", "/app/data/app.db", "/app/data/app.db-wal")},
			r:    fakeReader{stats: map[string]Stat{"/app/data/app.db": file(10, start.Add(time.Second)), "/app/data/app.db-wal": file(5, start.Add(time.Second))}},
			want: []want{{"/app/data", ReasonSQLite, "", 2, 15}},
		},
		{
			name: "sqlite directly in the working directory is blocked, not hidden",
			c:    Container{WorkingDir: "/app", Changes: add("/app/app.db")},
			r:    fakeReader{stats: map[string]Stat{"/app/app.db": file(10, later)}},
			want: []want{{"/app", ReasonSQLite, BlockedWorkdir, 1, 10}},
		},
		{
			name: "wordpress uploads in a volume over the code",
			c:    Container{WorkingDir: "/var/www/html", Mounts: []Mount{{Path: "/var/www/html", Anonymous: true}}},
			r: fakeReader{volumes: map[string]VolumeListing{"/var/www/html": {Complete: true, Files: []File{
				{Path: "/var/www/html/index.php", Size: 9, ModTime: start.Add(-time.Hour)},
				{Path: "/var/www/html/wp-content/uploads/2026/a.jpg", Size: 50, ModTime: later},
			}}}},
			want: []want{{"/var/www/html/wp-content/uploads", ReasonImageVolume, "", 1, 50}},
		},
		{
			name: "next cache and code",
			c:    Container{WorkingDir: "/app", Changes: add("/app/.next/cache/x", "/app/server.js", "/tmp/a", "/var/log/b")},
			r:    fakeReader{stats: map[string]Stat{}}, other: 4, aside: 1,
		},
		{
			name: "nginx default file and a named volume",
			c: Container{Mounts: []Mount{{Path: "/data"}}, Changes: append(add("/data/keep.db"),
				Change{Path: "/etc/nginx/conf.d/default.conf", Kind: KindModified})},
			other: 1, aside: 1,
		},
		{
			name: "start-up output only",
			c:    Container{WorkingDir: "/app", Changes: add("/var/lib/tool", "/var/lib/tool/id")},
			r:    fakeReader{stats: map[string]Stat{"/var/lib/tool/id": file(3, start.Add(5*time.Second))}}, other: 1, aside: 1,
		},
		{
			name: "unreadable image volume is not an all clear",
			c:    Container{Mounts: []Mount{{Path: "/data", Anonymous: true}}}, unchecked: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.c.Created, tc.c.Started = start, start
			got := Analyze(context.Background(), tc.c, tc.r, Limits{MaxChanges: 100, MaxStats: 50, StartGrace: time.Minute, CodeRoots: []string{"/app"}})
			all := append(append([]Folder{}, got.Folders...), got.Blocked...)
			if len(all) != len(tc.want) || got.Unchecked != tc.unchecked {
				t.Fatalf("got %+v", got)
			}
			if tc.other > 0 && got.Other != tc.other {
				t.Errorf("other = %d, want %d", got.Other, tc.other)
			}
			if got.Aside != tc.aside || (tc.aside > 0) != (len(got.AsideIn) > 0) {
				t.Errorf("set aside = %d in %v, want %d", got.Aside, got.AsideIn, tc.aside)
			}
			for i, w := range tc.want {
				if f := all[i]; f.Path != w.path || f.Reason != w.reason || f.Blocked != w.blocked || f.Files != w.files || f.Bytes != w.bytes {
					t.Errorf("folder = %+v, want %+v", f, w)
				}
			}
		})
	}
}

// A folder is copied whole, so what the check set aside inside it is not lost.
func TestReportOtherOutside(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	added := func(p string) Change { return Change{Path: p, Kind: KindAdded} }
	r := Analyze(context.Background(), Container{WorkingDir: "/app", Created: start, Started: start, Changes: []Change{
		added("/app/data"), added("/app/data/app.db"), added("/app/data/app.log"), added("/app/data/cache/x"), added("/tmp/y"),
	}}, fakeReader{stats: map[string]Stat{"/app/data/app.db": {Mode: 0o644, Size: 1, ModTime: start.Add(time.Hour)}}}, Limits{MaxStats: 100})
	if r.Other != 3 || r.OtherOutside([]string{"/app/data"}) != 1 || r.OtherOutside(nil) != 3 {
		t.Errorf("other = %d, outside = %d, in = %v", r.Other, r.OtherOutside([]string{"/app/data"}), r.OtherIn)
	}
}

func TestAnalyzeNginxStartupEdit(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	const conf = "/etc/nginx/conf.d/default.conf"
	tests := []struct {
		name, image, path, kind string
		written                 time.Time
		aside                   int
	}{
		{"entrypoint edit", "nginx:1.27-alpine", conf, KindModified, start, 0},
		{"digest reference", "docker.io/library/nginx@sha256:abc", conf, KindModified, start, 0},
		{"edited later", "nginx", conf, KindModified, start.Add(time.Hour), 1},
		{"new file beside it", "nginx", "/etc/nginx/conf.d/site.conf", KindAdded, start, 1},
		{"added in place of it", "nginx", conf, KindAdded, start, 1},
		{"another image", "acme/web:1", conf, KindModified, start, 1},
		{"unknown image", "", conf, KindModified, start, 1},
	}
	for _, tt := range tests {
		c := Container{Image: tt.image, Created: start, Started: start, Changes: []Change{{Path: tt.path, Kind: tt.kind}}}
		r := fakeReader{stats: map[string]Stat{tt.path: {Mode: 0o644, Size: 1, ModTime: tt.written}}}
		got := Analyze(context.Background(), c, r, Limits{MaxChanges: 10, MaxStats: 10, StartGrace: time.Minute})
		if got.Aside != tt.aside {
			t.Errorf("%s: aside = %d, want %d", tt.name, got.Aside, tt.aside)
		}
	}
}
