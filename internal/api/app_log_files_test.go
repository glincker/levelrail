package api

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

const logFileSecret = "logfile-8c1e44aa-credential" //nolint:gosec // synthetic test value

type fakeLogFileRuntime struct {
	*fakeArchiveRuntime
	stats   map[string]docker.PathStat
	outputs map[string]string
	// readErrs ends a command's output with an error, as a non-zero exit or a timeout does.
	readErrs map[string]error
	ran      []string
}

func (f *fakeLogFileRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.ran = append(f.ran, cmd[0])
	out, ok := f.outputs[cmd[0]+" "+cmd[len(cmd)-1]]
	if !ok {
		out, ok = f.outputs[cmd[0]]
	}
	if !ok {
		return nil, &docker.ExecExitError{ExitCode: 127}
	}
	if err := f.readErrs[cmd[0]]; err != nil {
		return io.NopCloser(io.MultiReader(strings.NewReader(out), iotest.ErrReader(err))), nil
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (f *fakeLogFileRuntime) CopyFromContainer(_ context.Context, _, p string, _ int64) (io.ReadCloser, docker.PathStat, error) {
	st, ok := f.stats[p]
	if !ok {
		return nil, st, docker.ErrArchivePathNotFound
	}
	return io.NopCloser(bytes.NewReader(f.tarBytes)), st, nil
}

func newLogFilesTest(t *testing.T, f *fakeLogFileRuntime) func(query string) *httptest.ResponseRecorder {
	t.Helper()
	_, _, get := newLogFilesRouter(t, f)
	return get
}

func newLogFilesRouter(t *testing.T, f *fakeLogFileRuntime) (*Router, *store.DB, func(query string) *httptest.ResponseRecorder) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithExecRuntime(func(string) (docker.Runtime, error) { return f, nil }))
	cookie := loginTestSession(t, rt, db)
	seedExecApp(t, db)
	return rt, db, func(suffix string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/log-files"+suffix, ""))
		return rec
	}
}

func logFileFake() *fakeLogFileRuntime {
	return &fakeLogFileRuntime{
		fakeArchiveRuntime: &fakeArchiveRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}}},
		stats:              map[string]docker.PathStat{},
		outputs:            map[string]string{},
	}
}

func TestLogFilesListAndTailMasked(t *testing.T) {
	secretmask.Add(logFileSecret)
	const p = "/var/www/html/storage/logs/laravel.log"
	f := logFileFake()
	f.stats[p] = docker.PathStat{Size: 80, Mode: 0o644}
	f.outputs["find"] = "80|1767323045|" + p + "\n5|1767000000|/var/log/old.log\n"
	f.outputs["readlink"] = p + "\n"
	f.outputs["tail"] = "boot\nERROR db password " + logFileSecret + " refused\n"
	get := newLogFilesTest(t, f)

	var list logFilesResponse
	if err := json.Unmarshal(get("").Body.Bytes(), &list); err != nil || len(list.Files) != 2 || list.Files[0].Path != p || !list.Searchable {
		t.Fatalf("list = %+v, err = %v", list, err)
	}
	rec := get("/tail?lines=1&path=" + p)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, logFileSecret) || !strings.Contains(body, "ERROR db password") || strings.Contains(body, "boot") {
		t.Errorf("body = %s, want only the last line, masked", body)
	}
}

func TestLogFilesTailWithoutTailCopies(t *testing.T) {
	f := logFileFake()
	f.stats["/app/x.log"] = docker.PathStat{Size: 8, Mode: 0o644}
	f.stats["/app"] = docker.PathStat{Mode: os.ModeDir | 0o755}
	f.tarBytes = buildTar(t, []tar.Header{{Name: "x.log", Typeflag: tar.TypeReg, Mode: 0o644}}, "one\ntwo\n")
	get := newLogFilesTest(t, f)

	rec := get("/tail?path=/app/x.log")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lines":["one","two"]`) {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	f.stats["/app/x.log"] = docker.PathStat{Size: 1 << 30, Mode: 0o644}
	if rec := get("/tail?path=/app/x.log"); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("huge file status = %d, want 413", rec.Code)
	}
}

func TestLogFilesTailRefusals(t *testing.T) {
	f := logFileFake()
	link := docker.PathStat{Mode: os.ModeSymlink | 0o777}
	f.stats["/app/out.log"] = link
	f.stats["/app/env.log"] = link
	f.stats["/app/logs"] = docker.PathStat{Mode: os.ModeDir | 0o755}
	f.outputs["readlink /app/out.log"] = "/etc/shadow\n"
	f.outputs["readlink /app/env.log"] = "/proc/1/environ\n"
	f.outputs["readlink /app"] = "/app\n"
	f.outputs["readlink /app/logs"] = "/app/logs\n"
	get := newLogFilesTest(t, f)

	for p, want := range map[string]int{
		"/proc/self/environ": http.StatusForbidden,
		"/sys/kernel/x":      http.StatusForbidden,
		"/run/secrets/db":    http.StatusForbidden,
		"/app/../etc/passwd": http.StatusBadRequest,
		"/app/out.log":       http.StatusForbidden,
		"/app/env.log":       http.StatusForbidden,
		"/app/logs":          http.StatusBadRequest,
		"/app/missing.log":   http.StatusNotFound,
	} {
		if rec := get("/tail?path=" + p); rec.Code != want {
			t.Errorf("%s: status = %d, want %d, body = %s", p, rec.Code, want, rec.Body.String())
		}
	}
	for _, c := range f.ran {
		if c == "tail" {
			t.Fatal("tail ran for a refused path")
		}
	}
}

func TestMaskedLogLinesDropsCutLine(t *testing.T) {
	got := maskedLogLines([]byte("half-of-a-secret\nnext\n"), true, 10, &store.DesiredService{})
	if len(got) != 1 || got[0] != "next" {
		t.Errorf("lines = %q", got)
	}
}

func TestLogFilesFollowKeepsOneAuditRowAndReadBudget(t *testing.T) {
	const p = "/app/follow.log"
	f := logFileFake()
	f.stats[p] = docker.PathStat{Size: 4, Mode: 0o644}
	f.outputs["readlink"] = p + "\n"
	f.outputs["tail"] = "one\n"
	rt, db, get := newLogFilesRouter(t, f)
	rt.apiRateLimit = newAPIRateLimit(100, 1)
	gen := rt.statusBuckets.gen
	for i := range 5 {
		if rec := get("/tail?path=" + p); rec.Code != http.StatusOK {
			t.Fatalf("poll %d: status = %d, body = %s", i, rec.Code, rec.Body.String())
		}
	}
	if rt.statusBuckets.gen != gen {
		t.Error("a poll dropped the cached status buckets")
	}
	for range 2 {
		if rec := get("/tail?path=/proc/1/environ"); rec.Code != http.StatusForbidden {
			t.Fatalf("refusal status = %d", rec.Code)
		}
	}
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{Path: "/api/v1/apps/web/log-files/tail"})
	if err != nil {
		t.Fatal(err)
	}
	named, refused := 0, 0
	for _, e := range entries {
		switch {
		case e.StatusCode == http.StatusForbidden:
			refused++
		case e.Action == "app.log_file.read" && e.ActorID != "" && e.Ability == AbilityRoot && strings.Contains(e.Detail, p) && strings.Contains(e.Detail, `"replica":"0"`) && strings.Contains(e.Detail, `"node_id":`):
			named++
		}
	}
	if named != 1 || refused != 2 || len(entries) != 3 {
		t.Errorf("named = %d, refused = %d, rows = %d, want 1, 2 and 3", named, refused, len(entries))
	}
}

func TestLogFilesTailGrownFileIsCut(t *testing.T) {
	const p, window = "/app/grow.log", defaultLogTailMaxKB << 10
	f := logFileFake()
	f.stats[p] = docker.PathStat{Size: window - 100, Mode: 0o644}
	f.outputs["readlink"] = p + "\n"
	f.outputs["tail"] = "half-of-a-value\n" + strings.Repeat("x", window-21) + "\nend\n"
	rec := newLogFilesTest(t, f)("/tail?path=" + p)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, "half-of-a-value") || !strings.Contains(body, `"truncated":true`) {
		t.Errorf("status = %d, a full window must drop its first line and be marked truncated", rec.Code)
	}
}

func TestMaskedLogLinesMasksCutMultiLineSecret(t *testing.T) {
	svc := &store.DesiredService{Env: map[string]string{"DB_PASSWORD": "alpha-first-line\nbravo-second-line\ncharlie-third-line"}}
	for name, tc := range map[string]struct {
		raw  string
		cut  bool
		want []string
	}{
		"starts inside": {"st-line\nbravo-second-line\ncharlie-third-line\nok\n", true, []string{"[redacted]", "ok"}},
		"last line":     {"ond-line\ncharlie-third-line\nok\n", true, []string{"[redacted]", "ok"}},
		"ends inside":   {"ok\nalpha-first-line\nbravo-sec", false, []string{"ok", "[redacted]"}},
		"whole":         {"ok\nalpha-first-line\nbravo-second-line\ncharlie-third-line\n", false, []string{"ok", "[redacted]"}},
	} {
		if got := maskedLogLines([]byte(tc.raw), tc.cut, 10, svc); !slices.Equal(got, tc.want) {
			t.Errorf("%s: lines = %q, want %q", name, got, tc.want)
		}
	}
}

func TestResolveLogFileFollowsSecretFileLinks(t *testing.T) {
	f := logFileFake()
	f.stats["/data/key.log"] = docker.PathStat{Size: 4, Mode: 0o644}
	f.outputs["readlink /data/key.log"] = "/data/key.log\n"
	f.outputs["readlink /etc/app/key.log"] = "/data/key.log\n"
	svc := &store.DesiredService{Files: []store.ServiceFile{{Path: "/etc/app/key.log", Secret: true}}}
	_, _, err := resolveLogFile(context.Background(), f, f, "c1", "/data/key.log", svc)
	var refusal *logFileRefusal
	if !errors.As(err, &refusal) || refusal.status != http.StatusForbidden {
		t.Errorf("err = %v, want a refusal for the target of a linked secret file", err)
	}
}

func TestLogFilesListMarksPartialOutput(t *testing.T) {
	const whole = "5|1767000000|/var/log/a.log\n"
	for name, tc := range map[string]struct {
		out       string
		err       error
		truncated bool
	}{
		"timeout":      {whole + "7|1767000001|/var/log/b", context.DeadlineExceeded, true},
		"killed":       {whole, &docker.ExecExitError{ExitCode: 137}, true},
		"missing root": {whole, &docker.ExecExitError{ExitCode: 1}, false},
	} {
		f := logFileFake()
		f.outputs["find"] = tc.out
		f.readErrs = map[string]error{"find": tc.err}
		var list logFilesResponse
		if err := json.Unmarshal(newLogFilesTest(t, f)("").Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		if len(list.Files) != 1 || list.Files[0].Path != "/var/log/a.log" || list.Truncated != tc.truncated {
			t.Errorf("%s: list = %+v, want one whole record, truncated %v", name, list, tc.truncated)
		}
	}
}
