package registrymirror

import "testing"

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

func TestPullLine(t *testing.T) {
	const ref = "ghcr.io/glincker/levelrail-agent:1.7"
	if got := PullLine(ref, nil); got != "/usr/bin/docker pull "+ref {
		t.Errorf("no fallbacks: %q", got)
	}
	got := PullLine(ref, []string{"docker.io/levelrail", "quay.io/levelrail", "ghcr.io/glincker", "bad://x"})
	want := "/bin/sh -c '( docker pull docker.io/levelrail/levelrail-agent:1.7 && docker tag docker.io/levelrail/levelrail-agent:1.7 " + ref +
		" ) || ( docker pull quay.io/levelrail/levelrail-agent:1.7 && docker tag quay.io/levelrail/levelrail-agent:1.7 " + ref +
		" ) || docker pull " + ref + "'"
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if c := Candidates("docker.io/moby/buildkit:v1", []string{"docker.io/x"}); len(c) != 1 {
		t.Errorf("foreign ref must not be rewritten: %v", c)
	}
}

func TestPullLinePinnedVerifiesDigestOnEveryCandidate(t *testing.T) {
	d := "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	ref := "ghcr.io/glincker/agent:1.2.3@" + d
	got := PullLine(ref, []string{"ghcr.io/glincker", "docker.io/levelrail"})
	want := "/bin/sh -c '( docker pull ghcr.io/glincker/agent@" + d + " && docker tag ghcr.io/glincker/agent@" + d + " ghcr.io/glincker/agent:1.2.3 ) || ( docker pull docker.io/levelrail/agent@" + d + " && docker tag docker.io/levelrail/agent@" + d + " ghcr.io/glincker/agent:1.2.3 )'"
	if got != want {
		t.Fatalf("PullLine pinned:\n got %s\nwant %s", got, want)
	}
	if RunRef(ref) != "ghcr.io/glincker/agent:1.2.3" {
		t.Fatalf("RunRef = %q", RunRef(ref))
	}
	if RunRef("ghcr.io/glincker/agent:edge") != "ghcr.io/glincker/agent:edge" {
		t.Fatal("RunRef must leave an unpinned ref alone")
	}
}
