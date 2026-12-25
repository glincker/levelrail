package imagekeep

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/registrypin"
	"github.com/glincker/levelrail/internal/store"
)

var digest = "sha256:" + strings.Repeat("c", 64)

func TestClassify(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		a    Access
		want string
	}{
		{"there", nil, Access{}, StateAvailable},
		{"gone after an earlier read", imageupdate.ErrImageNotFound, Access{ReadBefore: true}, StateGone},
		{"gone while the tag is readable", imageupdate.ErrImageNotFound, Access{TagRead: true}, StateGone},
		{"not found and never read", imageupdate.ErrImageNotFound, Access{}, StateNotChecked},
		{"refused", imageupdate.ErrCredentialsRequired, Access{ReadBefore: true}, StateNotAllowed},
		{"rate limited", imageupdate.ErrRateLimited, Access{}, StateRateLimited},
		{"unreachable", imageupdate.ErrRegistryRequest, Access{}, StateNotChecked},
	}
	for _, c := range cases {
		if got := Classify(c.err, c.a); got != c.want {
			t.Errorf("%s = %s, want %s", c.name, got, c.want)
		}
	}
	for _, prev := range []string{StateAvailable, StateMoved, StateGone, StateNotAllowed} {
		if got := Settle(prev, StateRateLimited); got != prev {
			t.Errorf("settle over %s = %s", prev, got)
		}
	}
	if got := Settle(StateNotChecked, StateRateLimited); got != StateRateLimited {
		t.Errorf("settle = %s", got)
	}
}

func TestDestination(t *testing.T) {
	t.Parallel()
	if _, err := Destination("docker.io", "me", "", "docker.io/library/nginx"); !errors.Is(err, ErrPublicDestination) {
		t.Errorf("docker hub: %v", err)
	}
	for host, want := range map[string]string{
		"reg.example.com": "reg.example.com/lr-kept/docker-io-library-nginx",
		"ghcr.io":         "ghcr.io/me/lr-kept-docker-io-library-nginx",
	} {
		got, err := Destination(host, "Me", "", "docker.io/library/nginx")
		if err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", host, got, err, want)
		}
	}
}

type records []store.KeptImage

func (r records) ListKeptImages(context.Context) ([]store.KeptImage, error) { return r, nil }

func TestMatch(t *testing.T) {
	t.Parallel()
	kept := records{{ID: "1", SourceRepo: "docker.io/library/nginx", SourceDigest: digest, CopyRef: "reg.example.com/lr-kept/x@" + digest, CredentialID: "c"}}
	login := func(_ context.Context, id, _ string) (*docker.RegistryAuth, error) {
		return &docker.RegistryAuth{Username: id}, nil
	}
	got, ok, err := Match(context.Background(), kept, login, "nginx:1.25", digest)
	if err != nil || !ok || got.Ref != kept[0].CopyRef || got.Auth.Username != "c" {
		t.Fatalf("match = %+v, %v, %v", got, ok, err)
	}
	if _, ok, _ = Match(context.Background(), kept, login, "nginx:1.25", "sha256:"+strings.Repeat("d", 64)); ok {
		t.Fatal("another digest matched")
	}
}

func TestLocal_FindsImagePulledThroughMirror(t *testing.T) {
	t.Parallel()
	ctx := registrypin.WithOverride(context.Background(), registrypin.Mirror{Rules: []string{"docker.io=art.example.com/hub"}}, nil)
	recs := []docker.ImageRecord{{ID: "x", RepoDigests: []string{"art.example.com/hub/library/nginx@" + digest}}}
	if _, ok := Local(ctx, recs, "docker.io/library/nginx", digest); !ok {
		t.Error("mirrored pull not found")
	}
	if _, ok := Local(context.Background(), recs, "docker.io/library/nginx", digest); ok {
		t.Error("matched another repository without a mirror")
	}
}

type deadSource struct{ Engine }

func (deadSource) ListAllImages(context.Context) ([]docker.ImageRecord, error) { return nil, nil }
func (deadSource) PullImage(context.Context, string, *docker.RegistryAuth) error {
	return errors.New("manifest unknown")
}

func TestRun_SourcePullFails(t *testing.T) {
	t.Parallel()
	_, err := Run(context.Background(), deadSource{}, nil, Job{SourceRepo: "docker.io/library/nginx", SourceDigest: digest, DestRepo: "reg.example.com/lr-kept/x"})
	if !errors.Is(err, ErrNoSource) {
		t.Fatalf("err = %v", err)
	}
}
