//go:build !windows

package dockerguard

import (
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

func TestSecretFileBindExemption(t *testing.T) {
	for _, dir := range []string{"/var/lib/levelrail-secrets", "/run/levelrail-secrets", "/dev/shm/levelrail-secrets"} {
		t.Run(dir, func(t *testing.T) {
			t.Setenv(docker.EnvSecretFilesDir, dir)
			p := PolicyFromHardening(docker.HardeningConfig{}, Tunables{})
			src := dir + "/web~ab/TOKEN"
			staged := docker.CreateDeclaration{BindPaths: []string{src}, SecretBinds: []string{src}}
			if v := p.checkHostPath(src, staged); len(v) != 0 {
				t.Errorf("staged secret refused: %+v", v)
			}
			for name, grant := range map[string]docker.CreateDeclaration{
				"app bind":     {BindPaths: []string{src}},
				"other secret": {BindPaths: []string{src}, SecretBinds: []string{dir + "/api~cd/TOKEN"}},
			} {
				if v := p.checkHostPath(src, grant); len(v) == 0 {
					t.Errorf("%s: allowed", name)
				}
			}
			root := docker.CreateDeclaration{BindPaths: []string{dir}, SecretBinds: []string{dir}}
			if v := p.checkHostPath(dir, root); len(v) == 0 {
				t.Error("secret root itself allowed")
			}
		})
	}
}
