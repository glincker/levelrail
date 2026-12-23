package registrymirror

import "testing"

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
