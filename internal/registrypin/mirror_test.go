package registrypin

import (
	"context"
	"testing"
)

func TestMirrorRewrite(t *testing.T) {
	const dg = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	prefix := Mirror{Prefix: "art.example.com/remote"}
	rules := Mirror{Rules: []string{"docker.io=art.example.com/hub", "ghcr.io=art.example.com/ghcr", "bad"}}
	cases := []struct {
		m         Mirror
		ref, want string
	}{
		{Mirror{}, "nginx", "nginx"},
		{prefix, "nginx", "art.example.com/remote/docker.io/library/nginx:latest"},
		{prefix, "ghcr.io/a/b:1", "art.example.com/remote/ghcr.io/a/b:1"},
		{prefix, "postgres:16" + dg, "art.example.com/remote/docker.io/library/postgres:16" + dg},
		{prefix, "art.example.com/remote/docker.io/library/nginx:1", "art.example.com/remote/docker.io/library/nginx:1"},
		{prefix, "127.0.0.1:5000/app:1", "127.0.0.1:5000/app:1"},
		{prefix, "registry.corp.internal/app:1", "registry.corp.internal/app:1"},
		{prefix, "sha256:0123456789abcdef", "sha256:0123456789abcdef"},
		{rules, "redis:7", "art.example.com/hub/library/redis:7"},
		{rules, "ghcr.io/a/b" + dg, "art.example.com/ghcr/a/b" + dg},
		{rules, "quay.io/a/b:1", "quay.io/a/b:1"},
	}
	for _, c := range cases {
		if got, _ := c.m.Rewrite(c.ref); got != c.want {
			t.Errorf("Rewrite(%q) = %q want %q", c.ref, got, c.want)
		}
	}
}

func TestPlatformRuleWins(t *testing.T) {
	ctx := WithOverride(context.Background(), Mirror{Rules: []string{"docker.io=art.example.com/hub"}}, nil)
	if got, want := Platform(ctx, "docker.io/moby/buildkit:v1", "m.example.com"), "art.example.com/hub/moby/buildkit:v1"; got != want {
		t.Errorf("got %q", got)
	}
	if got := Platform(ctx, "ghcr.io/o/agent:v1", "m.example.com"); got != "m.example.com/ghcr.io/o/agent:v1" {
		t.Errorf("prefix must still apply: %q", got)
	}
}

func TestPlatformCredential(t *testing.T) {
	ctx := WithOverride(context.Background(), Mirror{PlatformPrefix: "art.example.com/remote"},
		func(context.Context, string) (string, string, bool) { return "u", "p", true })
	if _, _, ok := PlatformCredential(ctx, "art.example.com/remote/docker.io/moby/buildkit:v1"); !ok {
		t.Error("an image under the prefix needs the login")
	}
	if _, _, ok := PlatformCredential(ctx, "art.example.com/other/app:v1"); ok {
		t.Error("login offered outside the prefix")
	}
	if got := Image(ctx, "nginx"); got != "nginx" {
		t.Errorf("the platform prefix must not rewrite pulls: %q", got)
	}
}

func TestApply(t *testing.T) {
	const dg = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	cases := []struct{ name, ref, prefix, want string }{
		{"empty prefix", "ghcr.io/glincker/levelrail-agent:v1", "", "ghcr.io/glincker/levelrail-agent:v1"},
		{"tag", "ghcr.io/glincker/levelrail-agent:v1", "m.daocloud.io", "m.daocloud.io/ghcr.io/glincker/levelrail-agent:v1"},
		{"digest kept", "docker.io/moby/buildkit:v0.34.1-rootless" + dg, "m.daocloud.io", "m.daocloud.io/docker.io/moby/buildkit:v0.34.1-rootless" + dg},
		{"path prefix", "ghcr.io/a/b:edge", "mirror.example.com:5000/proxy", "mirror.example.com:5000/proxy/ghcr.io/a/b:edge"},
		{"idempotent", "m.daocloud.io/ghcr.io/a/b:edge", "m.daocloud.io", "m.daocloud.io/ghcr.io/a/b:edge"},
		{"invalid prefix ignored", "ghcr.io/a/b:edge", "https://x.io", "ghcr.io/a/b:edge"},
		{"empty ref", "", "m.daocloud.io", ""},
	}
	for _, c := range cases {
		if got := Apply(c.ref, c.prefix); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	ok := []string{"", "m.daocloud.io", "mirror.example.com:5000/proxy", "localhost"}
	bad := []string{"https://m.daocloud.io", "m.daocloud.io/", "bad host", "-x.io", "a//b"}
	for _, v := range ok {
		if err := Validate(v); err != nil {
			t.Errorf("%q should be valid: %v", v, err)
		}
	}
	for _, v := range bad {
		if err := Validate(v); err == nil {
			t.Errorf("%q should be invalid", v)
		}
	}
}
