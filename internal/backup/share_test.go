package backup

import (
	"context"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeShareRuntime struct {
	fakeResticRuntime
	mounted []docker.ShareVolume
	removed []string
	// written is what the share keeps of an upload; short drops the tail.
	written string
	short   int
}

func (f *fakeShareRuntime) EnsureShareVolume(_ context.Context, v docker.ShareVolume) error {
	f.mounted = append(f.mounted, v)
	return nil
}

func (f *fakeShareRuntime) RemoveVolume(_ context.Context, name string) error {
	f.removed = append(f.removed, name)
	return nil
}

func (f *fakeShareRuntime) ExecWithInput(_ context.Context, _ string, cmd []string, in io.Reader) (io.ReadCloser, error) {
	f.cmds = append(f.cmds, cmd)
	b, _ := io.ReadAll(in)
	f.written = string(b[:len(b)-f.short])
	return io.NopCloser(strings.NewReader("")), nil
}

type fakeShares struct{ share store.NetworkShare }

func (f fakeShares) GetNetworkShare(context.Context, string) (store.NetworkShare, error) {
	return f.share, nil
}

func shareRestic(rt docker.Runtime) *Restic {
	return &Restic{
		Runtime: rt,
		Secrets: mapSecrets{ResticPasswordKey: testResticPassword, "password": "smb-secret"},
		Shares:  fakeShares{store.NetworkShare{ID: "s1", Name: "nas", Protocol: store.NetworkShareProtocolCIFS, Host: "10.0.0.5", RemotePath: "backups", Username: "bk"}},
	}
}

var shareDest = Destination{TargetID: "t1", Provider: "custom", Endpoint: "share://s1", Bucket: "lr/prod"}

func TestShareResticMountsPerRunAndCleansUp(t *testing.T) {
	rt := &fakeShareRuntime{}
	rt.reply = func([]string) (string, error) {
		return `{"message_type":"summary","snapshot_id":"abcdef0123456789","total_bytes_processed":7}`, nil
	}
	if _, err := shareRestic(rt).Backup(context.Background(), rt, shareDest, ResticSource{Service: "web", Volume: "data", DockerVolume: "web-data"}); err != nil {
		t.Fatal(err)
	}
	if len(rt.mounted) != 1 || len(rt.removed) != 1 || rt.removed[0] != rt.mounted[0].Name {
		t.Fatalf("mounted %d removed %v", len(rt.mounted), rt.removed)
	}
	vols := rt.specs[0].Volumes
	if len(vols) != 2 || vols[1].ContainerPath != "/repo" || vols[1].Name != rt.mounted[0].Name {
		t.Fatalf("volumes %+v", vols)
	}
	for _, c := range rt.cmds {
		if joined := strings.Join(c, " "); strings.Contains(joined, "smb-secret") || strings.Contains(joined, testResticPassword) {
			t.Fatalf("secret in argv: %s", joined)
		}
	}
	cfg, err := shareRestic(rt).config(context.Background(), shareDest)
	if err != nil || cfg.env["RESTIC_REPOSITORY"] != "/repo/lr/prod/restic-volumes" {
		t.Fatalf("repo %q err %v", cfg.env["RESTIC_REPOSITORY"], err)
	}
}

func TestShareUploadRefusesATruncatedObject(t *testing.T) {
	for name, short := range map[string]int{"complete": 0, "truncated": 3} {
		rt := &fakeShareRuntime{short: short}
		rt.reply = func(cmd []string) (string, error) {
			if cmd[0] == "stat" {
				return strconv.Itoa(len(rt.written)), nil
			}
			return "", nil
		}
		err := Routed{Restic: shareRestic(rt)}.Upload(context.Background(), shareDest, "db/app/dump.sql", strings.NewReader("0123456789"), 10)
		moved := slices.ContainsFunc(rt.cmds, func(c []string) bool { return c[0] == "mv" })
		if (err == nil) != (short == 0) || moved != (short == 0) {
			t.Errorf("%s: err %v moved %v", name, err, moved)
		}
		if len(rt.removed) != 1 {
			t.Errorf("%s: share volume not removed", name)
		}
	}
}

func TestShareObjectKeysStayInsideTheDestination(t *testing.T) {
	s := &shareSession{root: "/repo/lr"}
	for _, key := range []string{"", "..", "../x", "a/../../x"} {
		if _, err := s.path(key); err == nil {
			t.Errorf("%q accepted", key)
		}
	}
	for _, folder := range []string{"..", "a/../..", "/etc", "a'b"} {
		if got, err := CleanShareFolder(folder); err == nil {
			t.Errorf("folder %q accepted as %q", folder, got)
		}
	}
}

func TestParseShareList(t *testing.T) {
	got := parseShareList("4 ./db/a.sql\n9 ./other\nbad line\n", "db/")
	if len(got) != 1 || got[0] != (RemoteObject{Key: "db/a.sql", Size: 4}) {
		t.Fatalf("%+v", got)
	}
}
