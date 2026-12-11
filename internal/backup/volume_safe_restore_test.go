package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

// fakeSafetyRuntime records the shell scripts a restore runs against a populated volume.
type fakeSafetyRuntime struct {
	docker.Runtime
	scripts    []string
	removed    []string
	extractErr error
	copyErr    error
	found      string
	extracted  bool
}

func (f *fakeSafetyRuntime) Create(context.Context, docker.ContainerSpec) (string, error) {
	return "helper", nil
}
func (f *fakeSafetyRuntime) Start(context.Context, string) error        { return nil }
func (f *fakeSafetyRuntime) Remove(context.Context, string, bool) error { return nil }

func (f *fakeSafetyRuntime) RemoveVolume(_ context.Context, name string) error {
	f.removed = append(f.removed, name)
	return nil
}

func (f *fakeSafetyRuntime) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	script := cmd[len(cmd)-1]
	if len(cmd) > 3 && cmd[0] == "sh" {
		script = strings.Join(cmd[2:], " ")
	}
	f.scripts = append(f.scripts, script)
	out := ""
	switch {
	case strings.HasPrefix(script, "ls -A"):
		out = "app.db\n"
	case strings.HasPrefix(script, "cp -a"):
		if f.copyErr != nil {
			return nil, f.copyErr
		}
	case strings.HasPrefix(script, "find"):
		out = f.found
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (f *fakeSafetyRuntime) ExecWithInput(_ context.Context, _ string, cmd []string, in io.Reader) (io.ReadCloser, error) {
	f.scripts = append(f.scripts, strings.Join(cmd, " "))
	f.extracted = true
	_, _ = io.Copy(io.Discard, in)
	return io.NopCloser(strings.NewReader("")), f.extractErr
}

func (f *fakeSafetyRuntime) rolledBack() bool {
	for _, s := range f.scripts {
		if strings.Contains(s, "cp -a "+safetyMountPath+"/.") {
			return true
		}
	}
	return false
}

func testTar(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "./a", Typeflag: tar.TypeReg, Size: 3, Mode: 0o600}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRestoreSafetyCopy(t *testing.T) {
	tests := []struct {
		name                      string
		rt                        *fakeSafetyRuntime
		wantErr                   string
		wantRollback, wantExtract bool
	}{
		{name: "verified", rt: &fakeSafetyRuntime{found: "1 3"}, wantExtract: true},
		{name: "extract fails", rt: &fakeSafetyRuntime{extractErr: errors.New("short read")}, wantErr: "previous files were put back", wantExtract: true, wantRollback: true},
		{name: "files missing after extract", rt: &fakeSafetyRuntime{found: "0 0"}, wantErr: "do not match", wantExtract: true, wantRollback: true},
		{name: "no space for the copy", rt: &fakeSafetyRuntime{copyErr: errors.New("no space left")}, wantErr: "nothing was changed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (&ContainerVolumeRestorer{Runtime: tt.rt}).Restore(context.Background(), "app-web-data", bytes.NewReader(testTar(t)))
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("Restore() error = %v, want %q", err, tt.wantErr)
			}
			if tt.rt.extracted != tt.wantExtract || tt.rt.rolledBack() != tt.wantRollback {
				t.Errorf("extracted = %v rolled back = %v, want %v %v", tt.rt.extracted, tt.rt.rolledBack(), tt.wantExtract, tt.wantRollback)
			}
			if len(tt.rt.removed) != 1 || !strings.HasPrefix(tt.rt.removed[0], "app-web-data-safety-") {
				t.Errorf("removed volumes = %v, want the one safety volume", tt.rt.removed)
			}
		})
	}
}

func TestRestoreStopsAndResumesApp(t *testing.T) {
	var calls []string
	ctx := WithAppStopper(context.Background(), func(context.Context, string) (func(context.Context) error, error) {
		calls = append(calls, "stop")
		return func(context.Context) error { calls = append(calls, "resume"); return nil }, nil
	})
	rs := &fakeRestoreHistoryStore{}
	r := &RestoreRunner{Store: rs}
	// The backup does not exist, so the restore fails after the app was stopped.
	if err := r.RunVolumeRestore(ctx, "rsh_1", "web", "data", "app-web-data", "missing"); err == nil {
		t.Fatal("RunVolumeRestore() error = nil")
	}
	if strings.Join(calls, ",") != "stop,resume" || len(rs.started) != 1 || len(rs.finished) != 1 {
		t.Errorf("calls = %v started = %d finished = %d", calls, len(rs.started), len(rs.finished))
	}
}
