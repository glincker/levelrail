package backup

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type cloneFakeRuntime struct {
	docker.Runtime
	volumes  map[string]bool
	specs    []docker.ContainerSpec
	removed  []string
	fillErr  error
	running  bool
	suspends map[string]bool
}

func (f *cloneFakeRuntime) VolumeExists(_ context.Context, n string) (bool, error) {
	return f.volumes[n], nil
}
func (f *cloneFakeRuntime) EnsureVolume(_ context.Context, n string) error {
	f.volumes[n] = true
	return nil
}
func (f *cloneFakeRuntime) RemoveVolume(_ context.Context, n string) error {
	delete(f.volumes, n)
	f.removed = append(f.removed, n)
	return nil
}
func (f *cloneFakeRuntime) Create(_ context.Context, s docker.ContainerSpec) (string, error) {
	f.specs = append(f.specs, s)
	return "helper", nil
}
func (f *cloneFakeRuntime) Start(context.Context, string) error        { return nil }
func (f *cloneFakeRuntime) Remove(context.Context, string, bool) error { return nil }
func (f *cloneFakeRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if f.running && !strings.HasSuffix(name, ".prev") && !f.suspends["copy"] {
		return &docker.ContainerState{Running: true}, nil
	}
	return nil, nil
}
func (f *cloneFakeRuntime) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	_, _ = io.Copy(io.Discard, in)
	return io.NopCloser(strings.NewReader("")), f.fillErr
}
func (f *cloneFakeRuntime) Exec(context.Context, string, []string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("f\n")), nil
}

type cloneFakeStore struct {
	PITRHistoryStore
	rt       *cloneFakeRuntime
	status   string
	resolved bool
	note     string
	finished string
}

func (s *cloneFakeStore) GetBaseBackupHistory(context.Context, string) (store.BaseBackupHistory, error) {
	return store.BaseBackupHistory{ID: "b1", DatabaseName: "main", TargetID: "t1", Status: store.BackupStatusSucceeded, FinishedAt: "2026-01-01T00:00:00Z"}, nil
}
func (s *cloneFakeStore) GetBackupTarget(context.Context, string) (store.BackupTarget, error) {
	return store.BackupTarget{ID: "t1"}, nil
}
func (s *cloneFakeStore) StartPITRRestoreHistory(_ context.Context, h store.PITRRestoreHistory) error {
	s.note = h.Error
	return nil
}
func (s *cloneFakeStore) NotePITRRestoreHistory(_ context.Context, _, note string) error {
	s.note = note
	return nil
}
func (s *cloneFakeStore) ListRunningPITRRestoreHistory(context.Context) ([]store.PITRRestoreHistory, error) {
	return []store.PITRRestoreHistory{{ID: "h", Error: s.note}, {ID: "inplace"}}, nil
}
func (s *cloneFakeStore) FinishPITRRestoreHistory(_ context.Context, _, status, note, _ string) error {
	s.status, s.finished = status, note
	return nil
}
func (s *cloneFakeStore) ListPITRRestoreHistory(context.Context, string) ([]store.PITRRestoreHistory, error) {
	return nil, nil
}
func (s *cloneFakeStore) UpdateDatabaseSuspended(_ context.Context, n string, v bool) error {
	if n != "copy" {
		return errors.New("touched the source")
	}
	s.rt.suspends[n] = v
	return nil
}
func (s *cloneFakeStore) SetDatabaseVolumeResolved(context.Context, string) error {
	s.resolved = true
	return nil
}

type cloneFakeDownloader struct{}

func (cloneFakeDownloader) Download(context.Context, Destination, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("tar")), nil
}

type cloneFakeSecrets struct{}

func (cloneFakeSecrets) Resolve(context.Context, string, string) (string, error) { return "v", nil }

func TestPostgresPITRClone(t *testing.T) {
	cases := []struct {
		name        string
		existing    []string
		fillErr     error
		wantStatus  string
		wantRemoved []string
	}{
		{name: "success", wantStatus: store.BackupStatusSucceeded},
		{name: "existing target", existing: []string{"db-copy-data"}, wantStatus: store.BackupStatusFailed},
		{name: "partial volume cleaned", fillErr: errors.New("boom"), wantStatus: store.BackupStatusFailed, wantRemoved: []string{"db-copy-data"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := &cloneFakeRuntime{volumes: map[string]bool{"db-main-data": true, "db-main-wal-archive": true}, fillErr: tc.fillErr, suspends: map[string]bool{}}
			for _, v := range tc.existing {
				rt.volumes[v] = true
			}
			st := &cloneFakeStore{rt: rt}
			r := &PITRRunner{
				Store: st, Secrets: cloneFakeSecrets{}, Downloader: cloneFakeDownloader{}, Runtime: rt,
				WALVolume:       func(n string) string { return "db-" + n + "-wal-archive" },
				Nudge:           func() { rt.running = !rt.suspends["copy"] },
				TeardownTimeout: time.Second, StartupTimeout: time.Second, PromoteTimeout: time.Second, PollInterval: time.Millisecond,
			}
			err := r.RunPITRCloneRestore(context.Background(), "h", "main", "copy", "b1", "db-main", "db-copy", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
			if (err == nil) != (tc.wantStatus == store.BackupStatusSucceeded) || st.status != tc.wantStatus {
				t.Fatalf("err = %v, status = %q", err, st.status)
			}
			if !slices.Equal(rt.removed, tc.wantRemoved) {
				t.Errorf("removed = %v, want %v", rt.removed, tc.wantRemoved)
			}
			for _, spec := range rt.specs {
				for _, m := range spec.Volumes {
					if strings.HasPrefix(m.Name, "db-main") && (!m.ReadOnly || m.Name == "db-main-data") {
						t.Errorf("source volume mounted unsafely: %+v", m)
					}
				}
			}
			if tc.wantStatus == store.BackupStatusSucceeded && (!st.resolved || rt.suspends["copy"] || st.finished != cloneNote("copy", cloneDone)) {
				t.Errorf("resolved = %v, suspended = %v, note = %q", st.resolved, rt.suspends["copy"], st.finished)
			}
		})
	}
}

func TestRecoverInterruptedClones(t *testing.T) {
	for phase, wantRemoved := range map[string][]string{clonePreparing: nil, cloneFilling: {"db-copy-data"}} {
		rt := &cloneFakeRuntime{volumes: map[string]bool{"db-main-data": true, "db-copy-data": true}, suspends: map[string]bool{}}
		st := &cloneFakeStore{rt: rt, note: cloneNote("copy", phase)}
		r := &PITRRunner{Store: st, Runtime: rt}
		r.RecoverInterruptedClones(context.Background(), slog.New(slog.DiscardHandler), func(n string) string { return n })()
		if st.status != store.BackupStatusFailed || !slices.Equal(rt.removed, wantRemoved) || CloneFilling("copy") {
			t.Fatalf("%s: status %q removed %v", phase, st.status, rt.removed)
		}
	}
	if !strings.Contains(cloneAdoptScript, "SET log_statement = 'none';") || strings.Index(cloneAdoptScript, "SET log_statement") > strings.Index(cloneAdoptScript, "PASSWORD :'pw'") {
		t.Fatal("adopt session must silence statement logging before the password")
	}
}
