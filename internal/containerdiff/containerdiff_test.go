package containerdiff

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"testing"
)

func statOf(stats map[string]FileStat) StatFunc {
	return func(_ context.Context, p string) (FileStat, error) {
		s, ok := stats[p]
		if !ok {
			return FileStat{}, errors.New("gone")
		}
		return s, nil
	}
}

func file(mode fs.FileMode) FileStat { return FileStat{Mode: mode} }

func add(p string) Change { return Change{Path: p, Kind: KindAdded} }

func mod(p string) Change { return Change{Path: p, Kind: KindModified} }

var roomy = Limits{MaxEntries: 100, MaxStats: 100, MaxChanges: 1000}

func flaggedOf(r Report) map[string][]Reason {
	out := map[string][]Reason{}
	for _, e := range r.Entries {
		if e.Suspicious {
			out[e.Path] = e.Reasons
		}
	}
	return out
}

func check(t *testing.T, r Report, want map[string][]Reason) {
	t.Helper()
	got := flaggedOf(r)
	if !maps.EqualFunc(got, want, slices.Equal[[]Reason]) || r.Suspicious != len(want) {
		t.Fatalf("flagged = %v, want %v", got, want)
	}
}

func TestAnalyzeClassifies(t *testing.T) {
	changes := []Change{
		mod("/etc"), mod("/etc/passwd"), {Path: "/usr/bin/ls", Kind: KindDeleted},
		add("/opt/miner"), add("/opt/data.json"), add("/data/run.sh"), add("/root/.ssh/authorized_keys"),
	}
	rep := Analyze(context.Background(), changes, Layout{Mounts: []string{"/data"}}, statOf(map[string]FileStat{
		"/etc/passwd": file(0o644), "/opt/miner": file(0o755), "/opt/data.json": file(0o644),
		"/root/.ssh/authorized_keys": file(0o600),
	}), roomy)
	check(t, rep, map[string][]Reason{
		"/etc/passwd":                {ReasonCredential, ReasonModifiedFile},
		"/usr/bin/ls":                {ReasonSystemBinary},
		"/opt/miner":                 {ReasonExecutable},
		"/root/.ssh/authorized_keys": {ReasonCredential},
	})
	if rep.Total != 6 || rep.Unchecked != 0 || rep.Noise != 1 {
		t.Errorf("report = %+v", rep)
	}
}

func TestAnalyzeChecksNoiseDirs(t *testing.T) {
	rep := Analyze(context.Background(), []Change{add("/dev/shm/x"), add("/var/tmp/y"), add("/tmp/sess_abc")}, Layout{},
		statOf(map[string]FileStat{
			"/dev/shm/x": file(0o755), "/var/tmp/y": file(fs.ModeSetuid | 0o644), "/tmp/sess_abc": file(0o600),
		}), roomy)
	check(t, rep, map[string][]Reason{"/dev/shm/x": {ReasonExecutable}, "/var/tmp/y": {ReasonSetuid}})
}

func TestAnalyzeNoiseNamesAreOnlyCounted(t *testing.T) {
	rep := Analyze(context.Background(), []Change{add("/tmp/sess_abc"), mod("/var/log/a.log")}, Layout{},
		statOf(map[string]FileStat{"/tmp/sess_abc": file(0o600), "/var/log/a.log": file(0o644)}), roomy)
	if len(rep.Entries) != 0 || rep.Noise != 2 || rep.Suspicious != 0 || rep.Omitted != 0 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestAnalyzeSymlinks(t *testing.T) {
	link := func(target string) FileStat { return FileStat{Mode: fs.ModeSymlink | 0o777, LinkTarget: target} }
	rep := Analyze(context.Background(), []Change{add("/opt/a"), add("/opt/b"), add("/opt/c")}, Layout{},
		statOf(map[string]FileStat{"/opt/a": link("/tmp/evil"), "/opt/b": link("../usr/lib/x.so"), "/opt/c": link("/opt/data")}), roomy)
	check(t, rep, map[string][]Reason{"/opt/a": {ReasonSymlink}, "/opt/b": {ReasonSymlink}})
}

func TestAnalyzeExemptsOnlyAddedBytecode(t *testing.T) {
	added, changed := "/usr/local/lib/py/__pycache__/a.pyc", "/usr/local/lib/py/__pycache__/b.pyc"
	rep := Analyze(context.Background(), []Change{add(added), mod(changed)}, Layout{},
		statOf(map[string]FileStat{added: file(0o644), changed: file(0o644)}), roomy)
	check(t, rep, map[string][]Reason{changed: {ReasonSystemLibrary, ReasonModifiedFile}})
}

func TestAnalyzeStatBudgetIsNotStarved(t *testing.T) {
	var changes []Change
	for i := range 500 {
		changes = append(changes, add(fmt.Sprintf("/aaa/decoy%03d", i)))
	}
	changes = append(changes, add("/zzz/miner"))
	rep := Analyze(context.Background(), changes, Layout{}, func(_ context.Context, p string) (FileStat, error) {
		if p == "/zzz/miner" {
			return file(0o755), nil
		}
		return file(0o644), nil
	}, Limits{MaxEntries: 10, MaxStats: 4, MaxChanges: 1000})
	check(t, rep, map[string][]Reason{"/zzz/miner": {ReasonExecutable}})
	if rep.Unchecked != 497 {
		t.Errorf("unchecked = %d", rep.Unchecked)
	}
}

func TestAnalyzeAppCode(t *testing.T) {
	rep := Analyze(context.Background(), []Change{mod("/app/server.js"), add("/app/shell.php"), add("/app/upload.png")},
		Layout{WorkingDir: "/app"}, statOf(map[string]FileStat{
			"/app/server.js": file(0o644), "/app/shell.php": file(0o644), "/app/upload.png": file(0o644),
		}), roomy)
	check(t, rep, map[string][]Reason{"/app/server.js": {ReasonModifiedFile}, "/app/shell.php": {ReasonAddedCode}})
}

func TestAnalyzeCapsRawChanges(t *testing.T) {
	changes := []Change{add("/opt/a"), add("/opt/b"), add("/opt/c"), add("/usr/bin/z")}
	calls := 0
	rep := Analyze(context.Background(), changes, Layout{}, func(context.Context, string) (FileStat, error) {
		calls++
		return file(0o644), nil
	}, Limits{MaxEntries: 10, MaxStats: 10, MaxChanges: 2})
	if !rep.Truncated || rep.Total != 4 || rep.Unchecked != 2 || calls != 2 {
		t.Fatalf("calls = %d report = %+v", calls, rep)
	}
	check(t, rep, map[string][]Reason{"/usr/bin/z": {ReasonSystemBinary}})
}

func TestAnalyzeStartupRewriteIsListedNotFlagged(t *testing.T) {
	rep := Analyze(context.Background(), []Change{mod("/etc/nginx/conf.d/default.conf"), mod("/etc/nginx/nginx.conf")},
		Layout{}, statOf(map[string]FileStat{
			"/etc/nginx/conf.d/default.conf": file(0o644), "/etc/nginx/nginx.conf": file(0o644),
		}), roomy)
	check(t, rep, map[string][]Reason{"/etc/nginx/nginx.conf": {ReasonModifiedFile}})
	if len(rep.Entries) != 2 {
		t.Fatalf("entries = %+v", rep.Entries)
	}
}

func TestAnalyzeAddedCodeWithoutWorkingDir(t *testing.T) {
	changes := []Change{add("/var/www/shell.php"), add("/drop.sh"), add("/home/u/a.py")}
	stats := statOf(map[string]FileStat{"/var/www/shell.php": file(0o644), "/drop.sh": file(0o644), "/home/u/a.py": file(0o644)})
	lim := roomy
	lim.CodeRoots = []string{"/var/www"}
	for _, dir := range []string{"", "/"} {
		check(t, Analyze(context.Background(), changes, Layout{WorkingDir: dir}, stats, lim), map[string][]Reason{
			"/var/www/shell.php": {ReasonAddedCode}, "/drop.sh": {ReasonAddedCode},
		})
	}
	check(t, Analyze(context.Background(), changes, Layout{WorkingDir: "/app"}, stats, lim), map[string][]Reason{})
}
