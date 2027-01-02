package proxyrepo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

type fakeRuntime struct {
	output string
	spec   docker.ContainerSpec
	calls  []string
}

func (f *fakeRuntime) Create(_ context.Context, s docker.ContainerSpec) (string, error) {
	f.spec = s
	return "c1", nil
}
func (f *fakeRuntime) Start(context.Context, string) error        { return nil }
func (f *fakeRuntime) Remove(context.Context, string, bool) error { return nil }

func (f *fakeRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.calls = append(f.calls, strings.Join(cmd, " "))
	// Each run has its own marker, so the answer is written with the one asked for.
	_, after, _ := strings.Cut(f.calls[len(f.calls)-1], "echo \"")
	marker, _, _ := strings.Cut(after, "$?")
	return io.NopCloser(strings.NewReader(strings.ReplaceAll(f.output, "lr-exit=", marker))), nil
}

func (f *fakeRuntime) ExecWithInput(_ context.Context, _ string, cmd []string, in io.Reader) (io.ReadCloser, error) {
	f.calls = append(f.calls, strings.Join(cmd, " "))
	_, err := io.Copy(io.Discard, in)
	return io.NopCloser(strings.NewReader("")), err
}

var testConfig = CheckConfig{Images: map[Engine]string{EngineNginx: "nginx:test"}, MemoryBytes: 64 << 20, NanoCPUs: 5e8, Timeout: time.Minute}

var nginxFiles = []File{{Name: "site.conf", Body: []byte("server { location / { proxy_pass http://api:80; } }\n")}}

func TestCheckerArgsHaveNoNetworkOrMounts(t *testing.T) {
	rt := &fakeRuntime{output: "ok\nlr-exit=0\n"}
	res := Check(context.Background(), rt, testConfig, EngineNginx, nginxFiles)
	if res.Verdict != VerdictPassed {
		t.Fatalf("verdict = %s, findings %v", res.Verdict, res.Findings)
	}
	s := rt.spec
	if s.NetworkMode != "none" || !s.Hardened || s.User == "" || strings.HasPrefix(s.User, "0") {
		t.Errorf("sandbox not locked down: network %q hardened %v user %q", s.NetworkMode, s.Hardened, s.User)
	}
	if len(s.Volumes)+len(s.BindMounts)+len(s.Ports)+len(s.Env)+len(s.CapAdd)+len(s.HardenedCapAdd)+len(s.Devices) != 0 || s.Network != nil {
		t.Errorf("sandbox has host access: %+v", s)
	}
	if s.PidsLimit <= 0 || s.Resources == nil || s.Resources.MemoryBytes <= 0 || s.Resources.NanoCPUs != testConfig.NanoCPUs {
		t.Errorf("sandbox has no limits: %+v", s)
	}
}

func TestUnresolvedUpstreamIsNotAPass(t *testing.T) {
	cases := map[string]struct {
		output string
		want   Verdict
	}{
		"unresolved name": {`nginx: [emerg] host not found in upstream "db" in /tmp/repo/site.conf:1` + "\nlr-exit=1\n", VerdictCouldNotCheck},
		"missing file":    {`nginx: [emerg] open() "/etc/x" failed (2: No such file or directory) in /tmp/repo/site.conf:1` + "\nlr-exit=1\n", VerdictCouldNotCheck},
		"killed":          {"lr-exit=137\n", VerdictCouldNotCheck},
		"no answer":       {"nginx: starting", VerdictCouldNotCheck},
		"guessed marker":  {"lr-exit-0011223344556677=0\n", VerdictCouldNotCheck},
		// Only the 1 of 137 fits, which alone would read as a refused configuration.
		"cut exit code": {strings.Repeat("x", maxCheckOutput-len("lr-exit-0011223344556677=")) + "lr-exit=137\n", VerdictCouldNotCheck},
		"bad directive": {`nginx: [emerg] unknown directive "servr" in /tmp/repo/site.conf:3` + "\nlr-exit=1\n", VerdictFailed},
	}
	for name, tc := range cases {
		res := Check(context.Background(), &fakeRuntime{output: tc.output}, testConfig, EngineNginx, nginxFiles)
		if res.Verdict != tc.want {
			t.Errorf("%s: verdict = %s, want %s", name, res.Verdict, tc.want)
		}
		if tc.want == VerdictFailed && (len(res.Findings) != 1 || res.Findings[0].File != "site.conf" || res.Findings[0].Line != 3) {
			t.Errorf("%s: findings = %+v", name, res.Findings)
		}
	}
	if res := Check(context.Background(), nil, testConfig, EngineNginx, nginxFiles); res.Verdict != VerdictCouldNotCheck {
		t.Errorf("no runtime: verdict = %s", res.Verdict)
	}
	traefik := []File{{Name: "d.yml", Body: []byte("http: {}\n")}}
	if res := Check(context.Background(), nil, testConfig, EngineTraefik, traefik); res.Verdict != VerdictCouldNotCheck {
		t.Errorf("traefik: verdict = %s", res.Verdict)
	}
}

func TestRepoRejectsSymlinkAndTraversal(t *testing.T) {
	outside := t.TempDir()
	write(t, filepath.Join(outside, "secret.conf"), "x")
	lim := TreeLimits{MaxFiles: 2, MaxBytes: 16}
	for name, build := range map[string]func(root string) string{
		"file link": func(root string) string {
			link(t, filepath.Join(outside, "secret.conf"), filepath.Join(root, "a.conf"))
			return ""
		},
		"linked parent":  func(root string) string { link(t, outside, filepath.Join(root, "sub")); return "sub" },
		"parent segment": func(string) string { return "../x" },
		"too many": func(root string) string {
			for _, n := range []string{"a", "b", "c"} {
				write(t, filepath.Join(root, n), "1")
			}
			return ""
		},
		"too large": func(root string) string { write(t, filepath.Join(root, "a"), strings.Repeat("x", 17)); return "" },
	} {
		root := t.TempDir()
		sub := build(root)
		if files, err := LoadTree(root, sub, lim); err == nil {
			t.Errorf("%s: loaded %d files, want refusal", name, len(files))
		}
	}
}

func write(t *testing.T, p, body string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

type memStore struct{ releases []Release }

func (m *memStore) LatestProxyRelease(context.Context, string) (Release, bool, error) {
	if len(m.releases) == 0 {
		return Release{}, false, nil
	}
	return m.releases[len(m.releases)-1], true, nil
}
func (m *memStore) InsertProxyRelease(_ context.Context, r Release) error {
	m.releases = append(m.releases, r)
	return nil
}
func (m *memStore) PruneProxyReleases(context.Context, string, int) error { return nil }
func (m *memStore) SetProxyRepoChecked(context.Context, string, string, string, time.Time) error {
	return nil
}

func testService(t *testing.T, rt *fakeRuntime, body string) (*Service, *memStore) {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "site.conf"), body)
	st := &memStore{}
	return &Service{
		Store: st,
		Fetch: func(context.Context, Repo) (Checkout, error) {
			return Checkout{Dir: dir, Commit: "abc", Cleanup: func() {}}, nil
		},
		Runtime: func() Runtime { return rt },
		Settings: func(context.Context) Settings {
			return Settings{Tree: TreeLimits{MaxFiles: 10, MaxBytes: 1 << 20}, Check: testConfig, Keep: 5}
		},
		NewID: func() string { return "r" },
	}, st
}

func TestRepoRejectsSecret(t *testing.T) {
	// Built at run time so the source file holds nothing that looks like a key.
	key := "AKIA" + "IOSFODNN7" + "QWERTYZ"
	rt := &fakeRuntime{output: "lr-exit=0\n"}
	svc, _ := testService(t, rt, "server {\n  set $k \""+key+"\";\n}\n")
	rel, _, err := svc.Sync(context.Background(), Repo{ID: "1", Engine: EngineNginx}, TriggerManual, Push{})
	if err != nil {
		t.Fatal(err)
	}
	if rel.State != StateRejected || len(rel.Findings) == 0 || rel.Findings[0].Line != 2 {
		t.Fatalf("release = %+v", rel)
	}
	for _, f := range rel.Findings {
		if strings.Contains(f.Message, key) {
			t.Fatal("finding carries the secret value")
		}
	}
	if len(rt.calls) != 0 {
		t.Fatalf("checker ran on a leaked secret: %v", rt.calls)
	}
}

func TestSyncRecordsAnUnchangedCommitOnce(t *testing.T) {
	svc, st := testService(t, &fakeRuntime{output: "lr-exit=0\n"}, "server {}\n")
	repo := Repo{ID: "1", Engine: EngineNginx}
	for range 2 {
		if _, _, err := svc.Sync(context.Background(), repo, TriggerInterval, Push{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(st.releases) != 1 || st.releases[0].State != StateChecked {
		t.Fatalf("releases = %+v", st.releases)
	}
}

func TestSyncRecordsARepeatedNonAnswerOnce(t *testing.T) {
	rt := &fakeRuntime{output: "nginx: [emerg] host not found in upstream \"db\" in /tmp/repo/site.conf:1\nlr-exit=1\n"}
	svc, st := testService(t, rt, "server {}\n")
	sync := func(trigger string) bool {
		t.Helper()
		_, isNew, err := svc.Sync(context.Background(), Repo{ID: "1", Engine: EngineNginx}, trigger, Push{})
		if err != nil {
			t.Fatal(err)
		}
		return isNew
	}
	if !sync(TriggerInterval) || sync(TriggerInterval) || sync(TriggerWebhook) || len(st.releases) != 1 {
		t.Fatalf("releases = %d, want the same answer once", len(st.releases))
	}
	// A person who asks gets a record, and a changed answer is always recorded.
	if !sync(TriggerManual) {
		t.Fatal("a manual check was not recorded")
	}
	rt.output = "nginx: [emerg] host not found in upstream \"db\" in /tmp/repo/site.conf:2\nlr-exit=1\n"
	if !sync(TriggerInterval) {
		t.Fatal("a changed finding was not recorded")
	}
	rt.output = "lr-exit=0\n"
	if !sync(TriggerInterval) || st.releases[len(st.releases)-1].Verdict != VerdictPassed {
		t.Fatal("a recovered check was not recorded")
	}
}

func TestReserveAllowsOneCheckPerRepoAndALimit(t *testing.T) {
	svc := &Service{Settings: func(context.Context) Settings { return Settings{MaxParallel: 2} }}
	one, err := svc.Reserve(t.Context(), "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reserve(t.Context(), "1"); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second check of one repository = %v", err)
	}
	if _, err := svc.Reserve(t.Context(), "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Reserve(t.Context(), "3"); !errors.Is(err, ErrBusy) {
		t.Fatalf("check over the limit = %v", err)
	}
	one()
	if _, err := svc.Reserve(t.Context(), "3"); err != nil {
		t.Fatalf("after a release = %v", err)
	}
}

func TestRetryWaitGrowsOnlyWithFailedFetches(t *testing.T) {
	svc, _ := testService(t, &fakeRuntime{output: "lr-exit=0\n"}, "server {}\n")
	good, repo := svc.Fetch, Repo{ID: "1", Engine: EngineNginx}
	wait := func() time.Duration { return svc.RetryWait("1", 5*time.Minute, 15*time.Minute) }
	svc.Fetch = func(context.Context, Repo) (Checkout, error) { return Checkout{}, ErrAccessDenied }
	for i, want := range []time.Duration{10 * time.Minute, 15 * time.Minute, 15 * time.Minute} {
		if _, _, err := svc.Sync(context.Background(), repo, TriggerInterval, Push{}); err == nil || wait() != want {
			t.Fatalf("after %d failures: err %v wait %s, want %s", i+1, err, wait(), want)
		}
	}
	if got := svc.RetryWait("1", time.Hour, 15*time.Minute); got != time.Hour {
		t.Errorf("wait = %s, want never below the interval", got)
	}
	svc.Fetch = good
	if _, _, err := svc.Sync(context.Background(), repo, TriggerInterval, Push{}); err != nil || wait() != 5*time.Minute {
		t.Fatalf("after a good fetch: err %v wait %s", err, wait())
	}
}

func TestNameMustNotLookLikeAnID(t *testing.T) {
	r := Repo{Name: strings.Repeat("a1", 16), RepoURL: "https://git.example.invalid/o/r.git", Branch: "main", Engine: EngineNginx, Target: "edge"}
	if err := Validate(&r); err == nil || !strings.Contains(err.Error(), "repository id") {
		t.Fatalf("id shaped name = %v", err)
	}
	r.Name += "-x"
	if err := Validate(&r); err != nil {
		t.Fatalf("other name = %v", err)
	}
}

func TestIncludeAboveTheFolderIsRefused(t *testing.T) {
	files := []File{{Name: "nginx.conf", Body: []byte("http {\n include conf.d/*.conf;\n include ../../etc/passwd;\n # include ../x;\n include /etc/nginx/mime.types;\n}\n")}}
	plan, _ := planCheck(EngineNginx, files)
	got := uncheckable(EngineNginx, files, plan)
	if len(got) != 1 || got[0].File != "nginx.conf" || got[0].Line != 3 {
		t.Fatalf("findings = %+v, want only line 3", got)
	}
}

func TestSnippetsAndFetchCodes(t *testing.T) {
	files := []File{{Name: "a.conf", Body: []byte("one\ntwo\nthree\nfour\n")}}
	got := withSnippets([]Finding{{File: "a.conf", Line: 1}, {File: "a.conf", Line: 9}}, files)
	if got[0].SnippetStart != 1 || len(got[0].Snippet) != 3 || got[1].Snippet != nil {
		t.Fatalf("snippets = %+v", got)
	}
	for err, want := range map[error]string{
		ErrBranchNotFound:     ErrCodeNoRef,
		ErrAccessDenied:       ErrCodeDeny,
		ErrRepoNotFound:       ErrCodeNoGit,
		ErrCredential:         ErrCodeAuth,
		errors.New("timeout"): ErrCodeFetch,
	} {
		if code := fetchCode(fmt.Errorf("fetch: %w", err)); code != want {
			t.Errorf("fetchCode(%v) = %q, want %q", err, code, want)
		}
	}
}
