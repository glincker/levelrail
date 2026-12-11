package backup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// fakeNodeRuntime is a node's runtime as seen over the agent transport.
type fakeNodeRuntime struct {
	docker.Runtime
	volumes []string
	listErr error
	created []string
	ensured []string
	input   string
}

func (f *fakeNodeRuntime) ListNodeVolumes(context.Context) ([]docker.NamedVolume, error) {
	out := make([]docker.NamedVolume, 0, len(f.volumes))
	for _, v := range f.volumes {
		out = append(out, docker.NamedVolume{Name: v})
	}
	return out, f.listErr
}

func (f *fakeNodeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.created = append(f.created, spec.Volumes[0].Name)
	return "helper", nil
}

func (f *fakeNodeRuntime) EnsureVolume(_ context.Context, name string) error {
	f.ensured = append(f.ensured, name)
	return nil
}

func (f *fakeNodeRuntime) Start(context.Context, string) error        { return nil }
func (f *fakeNodeRuntime) Remove(context.Context, string, bool) error { return nil }

func (f *fakeNodeRuntime) Exec(context.Context, string, []string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("node-bytes")), nil
}

func (f *fakeNodeRuntime) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	b, err := io.ReadAll(in)
	f.input = string(b)
	return io.NopCloser(strings.NewReader("")), err
}

type fakeServiceGetter struct{ nodeID string }

func (f fakeServiceGetter) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return &store.DesiredService{Name: "web", NodeID: f.nodeID}, nil
}

func nodeFunc(rt *fakeNodeRuntime, resolveErr error) VolumeNodeFunc {
	return AppVolumeNodes(fakeServiceGetter{nodeID: "node-2"}, func(string) (docker.Runtime, error) {
		if resolveErr != nil {
			return nil, resolveErr
		}
		return rt, nil
	})
}

func TestRunVolumeBackup_RemoteNode(t *testing.T) {
	tests := []struct {
		name       string
		rt         *fakeNodeRuntime
		resolveErr error
		wantErr    string
		wantBody   string
	}{
		{name: "runs on the node", rt: &fakeNodeRuntime{volumes: []string{"app-web-data"}}, wantBody: "node-bytes"},
		{name: "node unreachable", rt: &fakeNodeRuntime{}, resolveErr: errors.New("not registered"), wantErr: "not reachable"},
		{name: "agent too old", rt: &fakeNodeRuntime{listErr: errors.New("lacks capability")}, wantErr: "upgrade the node agent"},
		{name: "volume missing on node", rt: &fakeNodeRuntime{}, wantErr: "does not exist on the node"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hs := &fakeHistoryStore{targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()}}
			up := &fakeUploader{}
			local := &fakeVolumeArchiver{content: "local-bytes"}
			r := &Runner{Store: hs, Secrets: newTestSecrets(), VolumeArchiver: local, Uploader: up, Nodes: nodeFunc(tt.rt, tt.resolveErr)}

			err := r.RunVolumeBackup(context.Background(), "bkh_1", "web", "data", "app-web-data", "bkt_test", "")

			if local.gotVolumeName != "" {
				t.Errorf("local archiver ran for volume %q of an app on another node", local.gotVolumeName)
			}
			if up.gotBody != tt.wantBody {
				t.Errorf("uploaded = %q, want %q", up.gotBody, tt.wantBody)
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("RunVolumeBackup() error = %v", err)
				}
				return
			}
			if len(hs.finished) != 1 || hs.finished[0].status != store.BackupStatusFailed {
				t.Fatalf("finished = %+v, want one failed row", hs.finished)
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if len(tt.rt.created) != 0 {
				t.Errorf("helper created for volumes %v, want none", tt.rt.created)
			}
		})
	}
}

func TestRunVolumeRestore_RemoteNode(t *testing.T) {
	archive := string(make([]byte, 2*tarBlockBytes))
	for _, resolveErr := range []error{nil, errors.New("not registered")} {
		rs := &fakeRestoreHistoryStore{
			targets: map[string]store.BackupTarget{"bkt_test": newTestTarget()},
			backups: map[string]store.BackupHistory{"bkh_1": newTestVolumeBackup()},
		}
		local := &fakeVolumeRestorer{}
		rt := &fakeNodeRuntime{}
		r := &RestoreRunner{Store: rs, Secrets: newTestSecrets(), Downloader: &fakeDownloader{content: archive}, VolumeRestorer: local, Nodes: nodeFunc(rt, resolveErr)}

		err := r.RunVolumeRestore(context.Background(), "rsh_1", "web", "data", "app-web-data", "bkh_1")

		if local.gotVolumeName != "" {
			t.Errorf("local restorer ran for volume %q of an app on another node", local.gotVolumeName)
		}
		if resolveErr == nil && (err != nil || rt.input != archive) {
			t.Errorf("node restore: err = %v, node received %q", err, rt.input)
		}
		if resolveErr != nil && (err == nil || len(rt.created) != 0) {
			t.Errorf("unreachable node: err = %v, helpers = %v, want an error and none", err, rt.created)
		}
	}
}
