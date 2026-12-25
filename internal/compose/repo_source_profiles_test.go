package compose

import "testing"

func TestResolveRepo_BuildsOnlyEnabledProfiles(t *testing.T) {
	body := []byte("services:\n  web:\n    image: nginx:1\n  worker:\n    build: .\n    profiles: [jobs, debug]\n")
	for _, tc := range []struct {
		profiles []string
		builds   int
	}{{nil, 0}, {[]string{"other"}, 0}, {[]string{"debug"}, 1}} {
		got, err := ResolveRepo(body, RepoSource{
			Root: t.TempDir(), ComposePath: "compose.yaml", Profiles: tc.profiles,
			ImageFor: func(s string) string { return s + ":sha" },
		})
		if err != nil || len(got.Builds) != tc.builds {
			t.Fatalf("profiles %v: builds = %+v, %v, want %d", tc.profiles, got.Builds, err, tc.builds)
		}
	}
}
