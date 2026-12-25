package webhook

import (
	"net/http"
	"testing"
)

func TestParseForgeReleaseEvent(t *testing.T) {
	gitlab := func(action, released string) string {
		return `{"object_kind":"release","action":"` + action + `","tag":"v1.0.0","created_at":"2026-01-02 10:00:00 UTC","released_at":"` + released +
			`","commit":{"id":"abc"},"project":{"path_with_namespace":"org/web"}}`
	}
	gitea := func(action, draft, pre string) string {
		return `{"action":"` + action + `","release":{"tag_name":"v1.0.0","draft":` + draft + `,"prerelease":` + pre + `},"repository":{"full_name":"org/web"}}`
	}
	cases := []struct {
		name, forge, body string
		deploys           bool
	}{
		{"gitlab create", ForgeGitLab, gitlab("create", "2026-01-02 10:00:00 UTC"), true},
		{"gitlab upcoming", ForgeGitLab, gitlab("create", "2026-02-01 10:00:00 UTC"), false},
		{"gitlab update", ForgeGitLab, gitlab("update", "2026-01-02 10:00:00 UTC"), false},
		{"gitea published", ForgeGitea, gitea("published", "false", "false"), true},
		{"gitea draft", ForgeGitea, gitea("published", "true", "false"), false},
		{"gitea prerelease", ForgeGitea, gitea("published", "false", "true"), false},
		{"gitea updated", ForgeGitea, gitea("updated", "false", "false"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := ParseForgeReleaseEvent([]byte(tc.body), tc.forge)
			if err != nil {
				t.Fatal(err)
			}
			if got := ev.Skip == ""; got != tc.deploys {
				t.Fatalf("deploys = %v (skip %q), want %v", got, ev.Skip, tc.deploys)
			}
			if ev.Tag != "v1.0.0" {
				t.Errorf("tag = %q", ev.Tag)
			}
		})
	}
}

func TestIsForgeReleaseEvent(t *testing.T) {
	header := func(k, v string) http.Header {
		h := http.Header{}
		h.Set(k, v)
		return h
	}
	for _, h := range []http.Header{header(HeaderGitLabEvent, "Release Hook"), header(HeaderGiteaEventType, "release"), header(headerForgejoEventType, "release")} {
		if !IsForgeReleaseEvent(h) {
			t.Errorf("IsForgeReleaseEvent(%v) = false", h)
		}
	}
	for _, h := range []http.Header{header(HeaderGitHubEvent, "release"), header(HeaderGitLabEvent, "Tag Push Hook"), header(HeaderGiteaEventType, "push")} {
		if IsForgeReleaseEvent(h) {
			t.Errorf("IsForgeReleaseEvent(%v) = true", h)
		}
	}
}
