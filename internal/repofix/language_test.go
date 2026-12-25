package repofix

import (
	"crypto/sha256"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/langeol"
)

func TestNextImageRef(t *testing.T) {
	t.Parallel()
	node := VersionMove{Product: langeol.Node, To: "22", Old: func(c string) bool { return c == "16" }}
	debian := VersionMove{Product: langeol.Debian, To: "12", Codename: "bookworm", Old: func(c string) bool { return c == "11" }}
	for _, tc := range []struct {
		ref       string
		move      VersionMove
		next, why string
	}{
		{"node:16", node, "node:22", ""},
		{"docker.io/library/node:16.20-alpine", node, "docker.io/library/node:22-alpine", ""},
		{"node:16-buster", node, "", KeptSuffix},
		{"node:16@sha256:ab", node, "", KeptDigest},
		{"node:${NODE_VERSION}", node, "", KeptBuildArgument},
		{"node:22", node, "", ""},
		{"nginx:1.16", node, "", ""},
		{"debian:bullseye-slim", debian, "debian:bookworm-slim", ""},
		{"python:3.9-bullseye", debian, "", KeptSuffix},
	} {
		if next, why := NextImageRef(tc.ref, tc.move); next != tc.next || why != tc.why {
			t.Errorf("%s: %q %q, want %q %q", tc.ref, next, why, tc.next, tc.why)
		}
	}
}

func TestPlanVersionChange(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"Dockerfile":   "FROM node:16-alpine AS build\nRUN npm ci\nFROM node:16-alpine\n",
		"package.json": "{\n  \"engines\": {\n    \"node\": \"16.x\"\n  }\n}\n",
		".nvmrc":       "v16.20.1\n",
		"go.mod":       "module x\n\ngo 1.27\n",
	}
	read := func(p string) (string, bool, error) { s, ok := files[p]; return s, ok, nil }
	move := VersionMove{Product: langeol.Node, To: "22", Old: func(c string) bool { return c == "16" }}
	got, err := PlanVersionChange(Source{BuildType: "dockerfile"}, move, read)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range got.Files {
		paths = append(paths, f.Path)
	}
	if !slices.Equal(paths, []string{"Dockerfile", "package.json", ".nvmrc"}) || len(got.Kept) != 0 {
		t.Fatalf("files %v kept %v", paths, got.Kept)
	}
	if got.Files[0].After != "FROM node:22-alpine AS build\nRUN npm ci\nFROM node:22-alpine\n" || got.Files[2].After != "v22\n" {
		t.Fatalf("after: %q %q", got.Files[0].After, got.Files[2].After)
	}
	one := got.Seal(sha256.New(), Source{Repo: "a/b"}, move)
	if slices.Equal(one, got.Seal(sha256.New(), Source{Repo: "a/c"}, move)) {
		t.Fatal("the target is not part of the seal")
	}
}

func TestPlanVersionChangeKeeps(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"Dockerfile":   "FROM node:16\n",
		"package.json": "{\n  \"engines\": {\n    \"node\": \">=14 <18\"\n  }\n}\n",
		".nvmrc":       "lts/gallium\n",
	}
	read := func(p string) (string, bool, error) { s, ok := files[p]; return s, ok, nil }
	move := VersionMove{Product: langeol.Node, To: "22", Old: func(c string) bool { return c == "16" }}
	got, err := PlanVersionChange(Source{BuildType: "railpack"}, move, read)
	if err != nil {
		t.Fatal(err)
	}
	want := []Kept{{Path: "package.json", Reason: KeptRange}, {Path: ".nvmrc", Reason: KeptUnclear}}
	// A railpack build never reads the leftover Dockerfile.
	if len(got.Files) != 0 || !slices.Equal(got.Kept, want) {
		t.Fatalf("files %v kept %v", got.Files, got.Kept)
	}
	files["Dockerfile"] = "FROM $BASE\nCOPY --from=node:16 /a /b\n"
	got, err = PlanVersionChange(Source{BuildType: "dockerfile"}, move, read)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(got.Kept, Kept{Path: "Dockerfile", Reason: KeptBuildArgument}) || !slices.Contains(got.Kept, Kept{Path: "Dockerfile", Reason: KeptCopyFrom}) {
		t.Fatalf("kept %v", got.Kept)
	}
	if !gemfileRejects("ruby \"3.1.4\"\n", "3.4") || gemfileRejects("ruby \"~> 3.1\"\n", "3.4") {
		t.Fatal("Gemfile ruby line misread")
	}
}
