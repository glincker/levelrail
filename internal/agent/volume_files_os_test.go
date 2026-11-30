package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/volumefiles"
)

type fakeVolumeMounter struct {
	docker.Runtime
	dir   string
	calls int
}

func (f *fakeVolumeMounter) VolumeMountpointIfExists(context.Context, string) (string, error) {
	f.calls++
	return f.dir, nil
}

func TestRunVolumeFileRefusesWindowsNodes(t *testing.T) {
	tests := []struct {
		name    string
		goos    string
		wantErr error
	}{
		{"linux browses the mountpoint", "linux", nil},
		{"darwin browses the mountpoint", "darwin", nil},
		{"windows refuses before resolving", "windows", volumefiles.ErrWindowsNode},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			rt := &fakeVolumeMounter{dir: dir}
			rc, err := runVolumeFileOn(context.Background(), tt.goos, rt, &agentpb.VolumeFileOp{Kind: agentpb.VolumeFileOp_KIND_LIST, Volume: "data"}, nil)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if rt.calls != 0 {
					t.Fatalf("mountpoint resolved %d times on a refused node", rt.calls)
				}
				if !errors.Is(volumefiles.Classify(errors.New(err.Error())), volumefiles.ErrWindowsNode) {
					t.Fatalf("refusal does not survive the wire as text: %v", err)
				}
				return
			}
			entries, _, err := decodeList(rc)
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries = %v, err = %v", entries, err)
			}
		})
	}
}
