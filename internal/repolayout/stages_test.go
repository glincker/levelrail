package repolayout

import (
	"reflect"
	"strings"
	"testing"
)

func TestAnalyzeListsDockerfileStages(t *testing.T) {
	files := map[string]string{
		"Dockerfile": "# FROM x AS commented\nFROM --platform=$BUILDPLATFORM node:22 AS Build\r\nRUN make\n" +
			"from build as test\nFROM scratch\nFROM alpine AS runtime\nCOPY --from=build /a /a\n",
		"apps/a/Dockerfile": "FROM alpine\n",
		"apps/b/Dockerfile": "FROM alpine AS one\n" + strings.Repeat("# pad\n", dockerfileReadBytes),
	}
	read := func(p string, limit int) ([]byte, error) {
		b := []byte(files[p])
		return b[:min(len(b), limit)], nil
	}
	got := Analyze([]string{"Dockerfile", "apps/a/Dockerfile", "apps/b/Dockerfile"}, read).DockerfileStages
	want := map[string][]string{"Dockerfile": {"build", "test", "runtime"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stages = %v, want %v", got, want)
	}
}
