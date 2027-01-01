package spec

import (
	"slices"
	"strings"
	"testing"
)

func TestParse_EntrypointAndBuildTarget(t *testing.T) {
	s, err := Parse([]byte(`version: 1
services:
  web:
    build:
      type: dockerfile
      target: runtime
    entrypoint: ["/app/start.sh"]
    port: 3000
`))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	web := s.Services["web"]
	if web.Build.Target != "runtime" || !slices.Equal(web.Entrypoint, []string{"/app/start.sh"}) {
		t.Fatalf("target = %q entrypoint = %v", web.Build.Target, web.Entrypoint)
	}
}

func TestValidateBuildTarget(t *testing.T) {
	for _, tc := range []struct {
		build Build
		want  string
	}{
		{Build{Type: BuildDockerfile, Target: "runtime"}, ""},
		{Build{Type: BuildRailpack, Target: "runtime"}, "only meaningful"},
		{Build{Type: BuildDockerfile, Target: "-bad"}, "not a valid"},
	} {
		err := tc.build.validateBuildTarget("web")
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%+v: error = %v, want %q", tc.build, err, tc.want)
		}
	}
}

func TestParse_EmptyEntrypointProgram(t *testing.T) {
	for entrypoint, ok := range map[string]bool{`[""]`: true, `["", "x"]`: false} {
		_, err := Parse([]byte("version: 1\nservices:\n  web:\n    build:\n      type: dockerfile\n    port: 3000\n    entrypoint: " + entrypoint + "\n"))
		if (err == nil) != ok {
			t.Errorf("entrypoint %s: error = %v", entrypoint, err)
		}
	}
}
