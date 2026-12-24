package build

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestExternalImages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Dockerfile")
	read := func(body string, args map[string]string) ([]string, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return ExternalImages(path, args)
	}

	got, err := read("# syntax=docker/dockerfile:1\nARG APP=other\nARG REF=${APP}-web\nFROM golang:1 AS Build\nFROM ${REF}:v1\n"+
		"COPY --from=build /a /a\nCOPY --from=0 /a /a\nCOPY --from=copied:1 /a /a\nRUN --mount=type=bind,\"from=mounted:1\",target=/m true\n"+
		"ONBUILD COPY --from=trigger:1 / /\nRUN <<EOT\nCOPY --from=text / /\nEOT\nFROM scratch\n", map[string]string{"APP": "stack"})
	want := []string{"docker/dockerfile:1", "golang:1", "stack-web:v1", "copied:1", "mounted:1", "trigger:1"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("images = %v, %v, want %v", got, err, want)
	}

	for name, body := range map[string]string{
		"custom frontend": "# syntax=evil/frontend\nFROM alpine\n",
		"slash frontend":  "// syntax=evil/frontend\nFROM alpine\n",
		"old frontend":    "# syntax=docker/dockerfile:1.0\nFROM alpine\n",
		"unset arg":       "ARG X\nFROM ${X:-alpine}\n",
		"builder arg":     "ARG X=a-${TARGETARCH}\nFROM $X\n",
		"stage arg":       "FROM alpine\nARG X=stack-web\nFROM $X\n",
		"copy variable":   "ARG X=a\nFROM alpine\nCOPY --from=$X / /\n",
	} {
		if got, err := read(body, nil); !errors.Is(err, ErrUntrustedDockerfile) {
			t.Errorf("%s = %v, %v, want a refusal", name, got, err)
		}
	}
	if _, err := read("FROM alpine\n", map[string]string{"BUILDKIT_SYNTAX": "evil/frontend"}); !errors.Is(err, ErrUntrustedDockerfile) {
		t.Errorf("BUILDKIT_SYNTAX = %v, want a refusal", err)
	}
	link := filepath.Join(dir, "Linked")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ExternalImages(link, nil); !errors.Is(err, ErrUntrustedDockerfile) {
		t.Errorf("link = %v, want a refusal", err)
	}
}
