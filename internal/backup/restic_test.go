package backup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/objectstore"
)

func TestResticKeys(t *testing.T) {
	id := strings.Repeat("a1", 32)
	key := ResticKey("web", "data", id)
	if !IsResticKey(key) || IsResticKey("restic/20260101.dump") {
		t.Fatalf("prefix detection wrong for %q", key)
	}
	if got, ok := resticSnapshotID(key); !ok || got != id {
		t.Fatalf("snapshot = %q %v", got, ok)
	}
	if _, ok := resticSnapshotID(ResticKey("web", "data", "pending-abc")); ok {
		t.Fatal("placeholder parsed as snapshot")
	}
}

func TestResticSupportsEndpoint(t *testing.T) {
	for ep, want := range map[string]bool{
		"": true, "https://x": true, "local://": true, "sftp+h:22": true,
		"dav+https://x": false, AgentEndpointScheme + "n1": false,
	} {
		if got := ResticSupports(ep); got != want {
			t.Errorf("ResticSupports(%q) = %v", ep, got)
		}
	}
}

func TestResticBackupKeepsSecretsOutOfArgvAndEnv(t *testing.T) {
	id := strings.Repeat("b", 64)
	rt := &fakeResticRuntime{}
	initialised := false
	rt.reply = func(cmd []string) (string, error) {
		line := strings.Join(cmd, " ")
		switch {
		case strings.Contains(line, "cat config") && !initialised:
			return "", exitErr(10, "no repo")
		case strings.Contains(line, " init"):
			initialised = true
		case strings.Contains(line, " backup "):
			return `{"message_type":"status"}` + "\n" + `{"message_type":"summary","snapshot_id":"` + id + `","total_bytes_processed":42}` + "\n", nil
		}
		return "", nil
	}
	res, err := testRestic(rt).Backup(context.Background(), nil, testResticDest(), ResticSource{Service: "web", Volume: "data", DockerVolume: "app-web-data", Excludes: []string{"certs/*.key"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.SnapshotID != id || res.Bytes != 42 || !initialised {
		t.Fatalf("result %+v initialised=%v", res, initialised)
	}
	spec := rt.specs[0]
	if len(spec.Env) != 0 || len(spec.Volumes) != 1 || !spec.Volumes[0].ReadOnly || !strings.Contains(spec.Image, "@sha256:") {
		t.Fatalf("spec %+v", spec)
	}
	all := strings.Join(spec.Command, " ") + strings.Join(spec.Entrypoint, " ")
	for _, c := range rt.cmds {
		all += " " + strings.Join(c, " ")
	}
	for _, secret := range []string{testResticPassword, "sk-very-secret"} {
		if strings.Contains(all, secret) {
			t.Fatalf("secret in argv: %s", all)
		}
	}
	if !strings.Contains(all, "--exclude=certs/*.key") {
		t.Fatalf("exclude missing: %s", all)
	}
	if rt.removed != len(rt.specs) {
		t.Fatalf("helpers left behind: %d of %d", rt.removed, len(rt.specs))
	}
}

func TestResticBackupFailures(t *testing.T) {
	id := strings.Repeat("c", 64)
	summary := `{"message_type":"summary","snapshot_id":"` + id + `","total_bytes_processed":100}`
	for name, tc := range map[string]struct {
		code int
		max  int64
		want error
	}{
		"partial read":   {code: 3},
		"bad password":   {code: 12},
		"unknown":        {code: 99},
		"over the limit": {max: 10, want: ErrBackupTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeResticRuntime{}
			rt.reply = func(cmd []string) (string, error) {
				if strings.Contains(strings.Join(cmd, " "), " backup ") {
					if tc.code != 0 {
						return summary, exitErr(tc.code, "boom "+testResticPassword+" sk-very-secret")
					}
					return summary, nil
				}
				return "", nil
			}
			_, err := testRestic(rt).Backup(context.Background(), nil, testResticDest(), ResticSource{Service: "w", Volume: "d", DockerVolume: "v", MaxBytes: tc.max})
			if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), testResticPassword) || strings.Contains(err.Error(), "sk-very-secret") {
				t.Fatalf("secret in error: %v", err)
			}
			if name != "bad password" && name != "unknown" {
				if last := strings.Join(rt.cmds[len(rt.cmds)-1], " "); !strings.Contains(last, "forget "+id) {
					t.Fatalf("snapshot not forgotten: %s", last)
				}
			}
		})
	}
}

var _ keyBorrower = (*objectstore.StorageCreds)(nil)

type borrowingSecrets struct {
	mapSecrets
	ref string
	err error
}

func (b borrowingSecrets) ConnectionRef(context.Context, string) (string, error) { return b.ref, b.err }

func TestResticKeepsBorrowedKeyOffOtherServers(t *testing.T) {
	id := strings.Repeat("e", 64)
	errDown := errors.New("secrets store is down")
	for name, tc := range map[string]struct {
		ref    string
		refErr error
		remote bool
		want   error
	}{
		"borrowed, other server": {ref: "cloudaccount:c1", remote: true, want: ErrBorrowedKeyRemote},
		"borrowed, this server":  {ref: "cloudaccount:c1"},
		"own key, other server":  {remote: true},
		"unknown, other server":  {refErr: errDown, remote: true, want: errDown},
	} {
		t.Run(name, func(t *testing.T) {
			rt := &fakeResticRuntime{reply: func([]string) (string, error) {
				return `{"message_type":"summary","snapshot_id":"` + id + `"}` + "\n", nil
			}}
			s := testRestic(rt)
			s.Secrets = borrowingSecrets{mapSecrets: mapSecrets{ResticPasswordKey: testResticPassword}, ref: tc.ref, err: tc.refErr}
			var node docker.Runtime
			if tc.remote {
				node = rt
			}
			_, err := s.Backup(context.Background(), node, testResticDest(), ResticSource{Service: "w", Volume: "d", DockerVolume: "v"})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.want != nil && len(rt.specs) != 0 {
				t.Fatal("a helper was created with the borrowed key")
			}
		})
	}
}

func TestRoutedSendsResticKeysToRestic(t *testing.T) {
	id := strings.Repeat("d", 64)
	rt := &fakeResticRuntime{reply: func([]string) (string, error) { return "tarbytes", nil }}
	r := Routed{Restic: testRestic(rt)}
	ctx := context.Background()
	rc, err := r.Download(ctx, testResticDest(), ResticKey("w", "d", id))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(got) != "tarbytes" || !strings.Contains(strings.Join(rt.cmds[0], " "), "dump "+id+":/vol /") {
		t.Fatalf("dump: %q %v", got, rt.cmds)
	}
	if err := r.Delete(ctx, testResticDest(), ResticKey("w", "d", id)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(rt.cmds[1], " "), "forget "+id+" --prune") {
		t.Fatalf("forget: %v", rt.cmds[1])
	}
	if err := r.Delete(ctx, testResticDest(), ResticKey("w", "d", "pending-x")); err != nil || len(rt.cmds) != 2 {
		t.Fatalf("placeholder delete ran restic: %v %v", err, rt.cmds)
	}
	if err := r.Upload(ctx, testResticDest(), ResticKey("w", "d", id), strings.NewReader("x"), 1); err == nil {
		t.Fatal("uploading over a snapshot key must fail")
	}
	if _, err := (Routed{}).Download(ctx, testResticDest(), ResticKey("w", "d", id)); err == nil {
		t.Fatal("missing restic engine must fail")
	}
}

func TestResticRepositoryPerBackend(t *testing.T) {
	r := testRestic(nil)
	r.LocalRootFn = func() string { return t.TempDir() }
	for name, tc := range map[string]struct {
		dest Destination
		repo string
	}{
		"custom": {testResticDest(), "s3:http://s3.example:9000/b/restic-volumes"},
		"aws":    {Destination{TargetID: "t", Region: "eu-west-1", Bucket: "b", AccessKeyID: "a", SecretAccessKey: "s"}, "s3:s3.eu-west-1.amazonaws.com/b/restic-volumes"},
		"local":  {Destination{TargetID: "t", Endpoint: "local://", Bucket: "dir"}, "/repo"},
		"sftp": {Destination{TargetID: "t", Endpoint: "sftp+nas.example:2222", Region: "ssh-ed25519 SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", Bucket: "bk", AccessKeyID: "me", SecretAccessKey: "private-key", PrivateKey: "KEY"}, //nolint:gosec // fake fingerprint
			"sftp:me@nas.example:bk/restic-volumes"},
	} {
		cfg, err := r.config(context.Background(), tc.dest)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if cfg.env["RESTIC_REPOSITORY"] != tc.repo {
			t.Errorf("%s: repo %q", name, cfg.env["RESTIC_REPOSITORY"])
		}
	}
	bad := testResticDest()
	bad.Endpoint, bad.PrivateKey = "sftp+nas:22", ""
	if _, err := r.config(context.Background(), bad); err == nil {
		t.Error("sftp without a private key must fail")
	}
}
