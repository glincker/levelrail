//go:build !windows

package dockerguard

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"

	"github.com/glincker/levelrail/internal/docker"
)

func TestManagedRepoBind(t *testing.T) {
	t.Parallel()
	data, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(data, "backups")
	repo := filepath.Join(root, "nas", "restic-volumes")
	for _, d := range []string{repo, filepath.Join(data, "secrets", "restic-volumes"), filepath.Join(root, "nas", "other")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	escape := filepath.Join(root, "link", "restic-volumes")
	inside := filepath.Join(root, "alias", "restic-volumes")
	if err := os.Symlink(filepath.Join(data, "secrets"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "nas"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	etcLeaf := filepath.Join(root, "leaf", "restic-volumes")
	if err := os.MkdirAll(filepath.Dir(etcLeaf), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", etcLeaf); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, root, source, declared string
		wantRule                     string
	}{
		{name: "managed repository", source: repo, declared: repo},
		{name: "app spec bind of the same path", source: repo, wantRule: RuleBindSensitive},
		{name: "declared a different repository", source: repo, declared: etcLeaf, wantRule: RuleBindSensitive},
		{name: "backup root itself", source: root, declared: root, wantRule: RuleBindSensitive},
		{name: "sibling directory", source: filepath.Join(root, "nas", "other"), declared: filepath.Join(root, "nas", "other"), wantRule: RuleBindSensitive},
		{name: "outside the backup root", source: filepath.Join(data, "secrets", "restic-volumes"), declared: filepath.Join(data, "secrets", "restic-volumes"), wantRule: RuleBindSensitive},
		{name: "dot dot", source: root + "/nas/../../secrets/restic-volumes", declared: root + "/nas/../../secrets/restic-volumes", wantRule: RuleBindSensitive},
		{name: "parent symlink out", source: escape, declared: escape, wantRule: RuleBindSensitive},
		{name: "parent symlink within root", source: inside, declared: inside, wantRule: RuleBindSensitive},
		{name: "leaf symlink to etc", source: etcLeaf, declared: etcLeaf, wantRule: RuleBindSensitive},
		{name: "missing directory", source: filepath.Join(root, "gone", "restic-volumes"), declared: filepath.Join(root, "gone", "restic-volumes"), wantRule: RuleBindSensitive},
		{name: "root is the data dir", root: data, source: repo, declared: repo, wantRule: RuleBindSensitive},
		{name: "no root configured", root: "-", source: repo, declared: repo, wantRule: RuleBindSensitive},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := PolicyFromHardening(docker.HardeningConfig{}, Tunables{}, data)
			p.DataDir = data
			configured := tc.root
			if configured == "" {
				configured = root
			}
			if configured != "-" {
				p.ManagedRepoRoot = func() string { return configured }
			}
			req := container.CreateRequest{HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeBind, Source: tc.source}}}}
			got := p.validateCreate(req, docker.CreateDeclaration{BindPaths: []string{tc.source}, ManagedRepoBind: tc.declared})
			if tc.wantRule == "" {
				if len(got) != 0 {
					t.Fatalf("violations = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Rule != tc.wantRule {
				t.Fatalf("violations = %+v, want %s", got, tc.wantRule)
			}
		})
	}
}
