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

const testEgressName = "lr-egress-proxy"

func TestPluginEgressBind(t *testing.T) {
	t.Parallel()
	data, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	egressDir := filepath.Join(data, "plugins", ".egress")
	sibling := filepath.Join(data, "plugins", "other")
	for _, d := range []string{egressDir, sibling, filepath.Join(data, "secrets")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(data, "plugins", "link")
	if err := os.Symlink(filepath.Join(data, "secrets"), link); err != nil {
		t.Fatal(err)
	}
	// plugins/.egress replaced by a symlink to secrets in a second data dir.
	data2, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(data2, "plugins"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(data2, "..", "elsewhere"), filepath.Join(data2, "plugins", ".egress")); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name, data, source string
		deny               bool
	}{
		{name: "exact egress dir", data: data, source: egressDir},
		{name: "data dir itself", data: data, source: data, deny: true},
		{name: "plugins parent", data: data, source: filepath.Join(data, "plugins"), deny: true},
		{name: "sibling", data: data, source: sibling, deny: true},
		{name: "secrets", data: data, source: filepath.Join(data, "secrets"), deny: true},
		{name: "child of egress dir", data: data, source: filepath.Join(egressDir, "x"), deny: true},
		{name: "dot dot escape", data: data, source: egressDir + "/../../secrets", deny: true},
		{name: "dot dot back into egress", data: data, source: data + "/plugins/other/../.egress", deny: true},
		{name: "symlink under plugins", data: data, source: filepath.Join(link, ".egress"), deny: true},
		{name: "egress dir is a symlink", data: data2, source: filepath.Join(data2, "plugins", ".egress"), deny: true},
		{name: "no data dir configured", data: "", source: egressDir, deny: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := PolicyFromHardening(docker.HardeningConfig{}, Tunables{}, data, data2)
			p.DataDir = tc.data
			p.PluginEgressName = testEgressName
			req := container.CreateRequest{HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeBind, Source: tc.source}}}}
			got := p.validateCreate(req, docker.CreateDeclaration{Name: testEgressName, BindPaths: []string{tc.source}})
			if !tc.deny {
				if len(got) != 0 {
					t.Fatalf("violations = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Rule != RuleBindSensitive {
				t.Fatalf("violations = %+v, want %s", got, RuleBindSensitive)
			}
		})
	}
}

func TestPluginEgressBindNeedsDeclaration(t *testing.T) {
	t.Parallel()
	data, _ := filepath.EvalSymlinks(t.TempDir())
	egressDir := filepath.Join(data, "plugins", ".egress")
	if err := os.MkdirAll(egressDir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := PolicyFromHardening(docker.HardeningConfig{}, Tunables{}, data)
	p.DataDir = data
	p.PluginEgressName = testEgressName
	req := container.CreateRequest{HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeBind, Source: egressDir}}}}
	got := p.validateCreate(req, docker.CreateDeclaration{Name: testEgressName})
	if len(got) != 1 || got[0].Rule != RuleBindUndeclared {
		t.Fatalf("violations = %+v, want %s", got, RuleBindUndeclared)
	}
}

func TestPluginEgressBindScopedToSidecar(t *testing.T) {
	t.Parallel()
	data, _ := filepath.EvalSymlinks(t.TempDir())
	egressDir := filepath.Join(data, "plugins", ".egress")
	if err := os.MkdirAll(egressDir, 0o700); err != nil {
		t.Fatal(err)
	}
	req := container.CreateRequest{HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeBind, Source: egressDir}}}}
	for name, tc := range map[string]struct {
		container, policyName string
		resolve               bool
	}{
		"another container name": {"evil", testEgressName, true},
		"no name configured":     {testEgressName, "", true},
		"host view unavailable":  {testEgressName, testEgressName, false},
		"empty container name":   {"", testEgressName, true},
	} {
		p := PolicyFromHardening(docker.HardeningConfig{}, Tunables{}, data)
		p.DataDir = data
		p.ResolveSymlinks = tc.resolve
		p.PluginEgressName = tc.policyName
		got := p.validateCreate(req, docker.CreateDeclaration{Name: tc.container, BindPaths: []string{egressDir}})
		if len(got) != 1 || got[0].Rule != RuleBindSensitive {
			t.Errorf("%s: violations = %+v, want %s", name, got, RuleBindSensitive)
		}
	}
}

func TestPluginRunDirBind(t *testing.T) {
	t.Parallel()
	data, _ := filepath.EvalSymlinks(t.TempDir())
	runA := filepath.Join(data, "plugins", "a", "run")
	runB := filepath.Join(data, "plugins", "b", "run")
	for _, d := range []string{runA, runB, filepath.Join(data, "secrets")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name, container, source string
		deny, noFlag            bool
	}{
		{name: "app named like a plugin without the flag", container: "lr-plugin-a", source: runA, deny: true, noFlag: true},
		{name: "own run dir", container: "lr-plugin-a", source: runA},
		{name: "other plugin run dir", container: "lr-plugin-a", source: runB, deny: true},
		{name: "plugin parent", container: "lr-plugin-a", source: filepath.Join(data, "plugins", "a"), deny: true},
		{name: "foreign container", container: "evil", source: runA, deny: true},
		{name: "empty id", container: "lr-plugin-", source: runA, deny: true},
		{name: "traversal id", container: "lr-plugin-../secrets", source: filepath.Join(data, "secrets", "run"), deny: true},
		{name: "secrets", container: "lr-plugin-a", source: filepath.Join(data, "secrets"), deny: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := PolicyFromHardening(docker.HardeningConfig{}, Tunables{}, data)
			p.DataDir = data
			p.ResolveSymlinks = true
			p.PluginNamePrefix = "lr-plugin-"
			req := container.CreateRequest{HostConfig: &container.HostConfig{Mounts: []mount.Mount{{Type: mount.TypeBind, Source: tc.source}}}}
			got := p.validateCreate(req, docker.CreateDeclaration{Name: tc.container, BindPaths: []string{tc.source}, PluginRunBind: !tc.noFlag})
			if !tc.deny {
				if len(got) != 0 {
					t.Fatalf("violations = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || got[0].Rule != RuleBindSensitive {
				t.Fatalf("violations = %+v, want %s", got, RuleBindSensitive)
			}
		})
	}
}
