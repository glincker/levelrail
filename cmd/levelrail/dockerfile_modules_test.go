package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Image builds only run at release, so a new local module must fail here first.
func TestDockerfilesCopyLocalModules(t *testing.T) {
	root := os.DirFS(filepath.Join("..", ".."))
	gomod, err := fs.ReadFile(root, "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	modules := regexp.MustCompile(`(?m)=> \./(\S+)$`).FindAllStringSubmatch(string(gomod), -1)
	if len(modules) == 0 {
		t.Fatal("no local replace directives found in go.mod")
	}
	files, err := fs.Glob(root, "deploy/docker/Dockerfile.*")
	if err != nil || len(files) == 0 {
		t.Fatalf("no Dockerfiles found: %v", err)
	}
	for _, file := range files {
		body, err := fs.ReadFile(root, file)
		if err != nil {
			t.Fatal(err)
		}
		before, _, found := strings.Cut(string(body), "RUN go mod download")
		if !found {
			continue
		}
		for _, m := range modules {
			if !strings.Contains(before, "COPY "+m[1]+"/go.mod ") {
				t.Errorf("%s: COPY %s/go.mod missing before go mod download", file, m[1])
			}
		}
	}
}
