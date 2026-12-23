package build

import (
	"context"
	"maps"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

func TestMirrorContexts(t *testing.T) {
	const dockerfile = "ARG V=1.27\nFROM golang:${V} AS build\nFROM build AS test\nFROM scratch\n" +
		"COPY --from=build /a /a\nCOPY --from=ghcr.io/o/tool:2 /t /t\nFROM nginx\n"
	got, err := mirrorContexts(registrymirror.Mirror{Prefix: "art.example.com"}, []byte(dockerfile), map[string]string{"V": "1.26"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"context:golang:1.26":      "docker-image://art.example.com/docker.io/library/golang:1.26",
		"context:ghcr.io/o/tool:2": "docker-image://art.example.com/ghcr.io/o/tool:2",
		"context:nginx":            "docker-image://art.example.com/docker.io/library/nginx:latest",
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestMirrorBuildAuthScopes(t *testing.T) {
	ctx := registrymirror.WithOverride(context.Background(),
		registrymirror.Mirror{Rules: []string{"docker.io=art.example.com/hub"}},
		func(context.Context, string) (string, string, bool) { return "u", "p", true })
	for name, tt := range map[string]struct {
		scopes []string
		want   string
	}{
		"mirrored repo":  {[]string{"repository:hub/library/nginx:pull"}, "u"},
		"other repo":     {[]string{"repository:other-team/app:pull"}, ""},
		"mixed":          {[]string{"repository:hub/a:pull", "repository:other-team/app:pull"}, ""},
		"push":           {[]string{"repository:hub/a:pull,push"}, ""},
		"basic, unbound": {nil, ""},
	} {
		if got := mirrorBuildAuth(ctx, "art.example.com", tt.scopes).Username; got != tt.want {
			t.Errorf("%s: user = %q, want %q", name, got, tt.want)
		}
	}
}
