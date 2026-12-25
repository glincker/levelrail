package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// shellRuntime runs helper scripts in a real shell on temporary folders that stand in for volumes.
type shellRuntime struct {
	docker.Runtime
	t       *testing.T
	root    string
	mounts  map[string]map[string]string
	specs   []string
	removed []string
	left    []docker.ContainerState
	// failOn cuts a script off: the first one that contains it does not run.
	failOn string
}

func newShellRuntime(t *testing.T) *shellRuntime {
	t.Helper()
	return &shellRuntime{t: t, root: t.TempDir(), mounts: map[string]map[string]string{}}
}

func (s *shellRuntime) dir(volume string) string {
	s.t.Helper()
	d := filepath.Join(s.root, volume)
	if err := os.MkdirAll(d, 0o750); err != nil {
		s.t.Fatal(err)
	}
	return d
}

func (s *shellRuntime) write(volume, file, body string) {
	s.t.Helper()
	p := filepath.Join(s.dir(volume), file)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// files lists the test safety volume as "name=content", sorted by name.
func (s *shellRuntime) files() string {
	s.t.Helper()
	entries, err := os.ReadDir(s.dir(testSafetyVolume))
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(s.dir(testSafetyVolume), e.Name()))
		if err != nil {
			s.t.Fatal(err)
		}
		out = append(out, e.Name()+"="+string(b))
	}
	return strings.Join(out, " ")
}

func (s *shellRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	id := fmt.Sprintf("id-%s-%d", spec.Name, len(s.specs))
	s.specs = append(s.specs, spec.Name)
	s.mounts[id] = map[string]string{}
	for _, v := range spec.Volumes {
		s.mounts[id][v.ContainerPath] = s.dir(v.Name)
	}
	return id, nil
}

func (s *shellRuntime) Start(context.Context, string) error { return nil }

func (s *shellRuntime) Remove(_ context.Context, id string, _ bool) error {
	s.removed = append(s.removed, id)
	return nil
}

func (s *shellRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	var out []docker.ContainerState
	for _, c := range s.left {
		// Docker's name filter sees the name with its slash.
		if strings.HasPrefix(strings.TrimPrefix(c.Name, "/"), prefix) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *shellRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if s.failOn != "" && strings.Contains(strings.Join(cmd, " "), s.failOn) {
		return nil, errors.New("cut off")
	}
	// Not every sync knows -f.
	pairs := []string{"sync -f " + safetyRootPath, "sync"}
	for path, dir := range s.mounts[id] {
		pairs = append(pairs, path, dir)
	}
	args := append([]string(nil), cmd...)
	args[2] = strings.NewReplacer(pairs...).Replace(args[2])
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).Output() //nolint:gosec // the package's own scripts on temporary folders
	if err != nil {
		return nil, fmt.Errorf("run %q: %w", args[2], err)
	}
	return io.NopCloser(strings.NewReader(string(out))), nil
}

const testSafetyVolume = "app-shop-uploads"

func findCopies(t *testing.T, s *shellRuntime) []SafetyCopy {
	t.Helper()
	entries, err := os.ReadDir(s.root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	copies, err := FindSafetyCopies(context.Background(), s, testSafetyVolume, names)
	if err != nil {
		t.Fatal(err)
	}
	return copies
}

func TestSafetyCopyMarks(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		failOn            string
		started, complete bool
	}{
		"whole":                       {"", true, true},
		"cut off while copying":       {"cp -a", true, false},
		"cut off before the end mark": {safetyCompleteFile, true, false},
		"cut off before the start":    {safetyStartedFile, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newShellRuntime(t)
			s.write(testSafetyVolume, "a.txt", "old")
			s.failOn = tc.failOn
			// The fake cannot delete volumes, so a cut off copy stays like after a restart.
			_, _ = takeSafetyCopy(withRestoreRun(context.Background(), "rst_1"), s, testSafetyVolume, "helper-1")
			s.failOn = ""
			copies := findCopies(t, s)
			if len(copies) != 1 || copies[0].Started != tc.started || copies[0].Complete != tc.complete {
				t.Fatalf("copies = %+v", copies)
			}
			if tc.started && copies[0].Run != "rst_1" {
				t.Errorf("run = %q", copies[0].Run)
			}
			if err := PutSafetyCopyBack(context.Background(), s, testSafetyVolume, copies[0], copies, nil); (err == nil) != tc.complete {
				t.Errorf("put back error = %v", err)
			}
			if got := s.files(); got != "a.txt=old" {
				t.Errorf("volume = %q", got)
			}
		})
	}
}

func TestFindSafetyCopies_OldCopyAndOtherVolumes(t *testing.T) {
	t.Parallel()
	s := newShellRuntime(t)
	// A copy from before the marks has the app's own files at its top.
	s.write(testSafetyVolume+"-safety-0123456789ab", "a.txt", "old")
	s.write(testSafetyVolume+"-safety-notes", "a.txt", "a volume of the app itself")
	s.write("app-shop-uploads2-safety-0123456789ab", "a.txt", "another volume")
	copies := findCopies(t, s)
	if len(copies) != 1 || copies[0].Started || copies[0].Complete || copies[0].Run != "" {
		t.Fatalf("copies = %+v", copies)
	}
}

func TestPutSafetyCopyBack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := newShellRuntime(t)
	s.write(testSafetyVolume, "a.txt", "old")
	if _, err := takeSafetyCopy(withRestoreRun(ctx, "rst_1"), s, testSafetyVolume, "helper-1"); err != nil {
		t.Fatal(err)
	}
	copies := findCopies(t, s)
	if len(copies) != 1 {
		t.Fatalf("copies = %+v", copies)
	}
	// The restore got half way, and its container still runs beside one of another volume.
	s.write(testSafetyVolume, "a.txt", "half")
	s.write(testSafetyVolume, "new.txt", "half")
	s.left = []docker.ContainerState{{ID: "helper-1", Name: restoreHelperPrefix + "x"}, {ID: "other", Name: restoreHelperPrefix + "y"}}
	s.removed = nil

	refused := errors.New("no longer allowed")
	err := PutSafetyCopyBack(ctx, s, testSafetyVolume, copies[0], copies, func(context.Context) error { return refused })
	if !errors.Is(err, refused) || s.files() != "a.txt=half new.txt=half" {
		t.Fatalf("a refusal must change nothing: %v, %q", err, s.files())
	}
	if got := strings.Join(s.removed, " "); !strings.Contains(got, "helper-1") || strings.Contains(got, "other") {
		t.Errorf("removed %q, want only the container of this volume", got)
	}

	// Cut off right after the volume was emptied: the copy is untouched and the same call finishes it.
	s.failOn = putBackScript
	for _, f := range []string{"a.txt", "new.txt"} {
		if err := os.Remove(filepath.Join(s.dir(testSafetyVolume), f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := PutSafetyCopyBack(ctx, s, testSafetyVolume, copies[0], copies, nil); err == nil {
		t.Fatal("a cut off copy must be an error")
	}
	s.failOn = ""
	if err := PutSafetyCopyBack(ctx, s, testSafetyVolume, copies[0], findCopies(t, s), nil); err != nil {
		t.Fatal(err)
	}
	if got := s.files(); got != "a.txt=old" {
		t.Errorf("volume = %q, want only the previous files and no mark", got)
	}
}

func TestEndVolumeWriters(t *testing.T) {
	t.Parallel()
	s := newShellRuntime(t)
	s.left = []docker.ContainerState{
		{ID: "ours", Name: writerName(restoreHelperPrefix, testSafetyVolume, "0123456789ab")},
		{ID: "copying", Name: "/" + writerName(safetyHelperPrefix, testSafetyVolume, "0123456789ab")},
		{ID: "older-version", Name: restoreHelperPrefix + "0123456789ab"},
		{ID: "other", Name: writerName(restoreHelperPrefix, "app-blog-uploads", "0123456789ab")},
	}
	if err := EndVolumeWriters(context.Background(), s, []string{testSafetyVolume}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(s.removed, " "); got != "ours older-version copying" {
		t.Errorf("removed %q", got)
	}
}

// markingStore is a history store that can take the proof off a running restore.
type markingStore struct {
	*fakeRestoreHistoryStore
	marked  int
	markErr error
}

func (m *markingStore) MarkVolumeRestoreChanging(context.Context, string) error {
	m.marked++
	return m.markErr
}

func TestRunVolumeRestore_ProvesWhenNothingChanged(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		download, mark, restore error
		marked                  int
		harmless                bool
	}{
		"download fails": {download: errors.New("no route"), harmless: true},
		"mark fails":     {mark: errors.New("disk trouble"), marked: 1, harmless: true},
		"restore fails":  {restore: errors.New("short read"), marked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			hs := &markingStore{markErr: tc.mark, fakeRestoreHistoryStore: &fakeRestoreHistoryStore{
				backups: map[string]store.BackupHistory{"bkh_1": newTestVolumeBackup()},
				targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()},
			}}
			restorer := &fakeVolumeRestorer{err: tc.restore}
			rr := &RestoreRunner{Store: hs, Secrets: newTestSecrets(), Downloader: &fakeDownloader{content: "tar", err: tc.download}, VolumeRestorer: restorer}
			if err := rr.RunVolumeRestore(context.Background(), "rsh_1", "web", "data", "app-web-data", "bkh_1"); err == nil {
				t.Fatal("error = nil")
			}
			if hs.started[0].Error != store.VolumeRestoreDownloadingMessage || hs.marked != tc.marked {
				t.Errorf("proof = %q, marked = %d", hs.started[0].Error, hs.marked)
			}
			if got := LeftVolumeAsBefore(hs.finished[0].errMsg); got != tc.harmless {
				t.Errorf("harmless = %v for %q", got, hs.finished[0].errMsg)
			}
			if tc.harmless && restorer.gotVolumeName != "" {
				t.Error("the volume was touched")
			}
		})
	}
}
