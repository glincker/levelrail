package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/defparse"
	"github.com/glincker/levelrail/internal/spec"
)

func TestInferUpDefinitionFile(t *testing.T) {
	const remote = "https://example.com/a/b.git"
	def := `{"schemaVersion":2,"dockerfilePath":"docker/App.Dockerfile"}`
	tests := []struct {
		name       string
		files      map[string]string
		flags      upFlags
		wantDocker string
		wantSrc    string
		wantErr    string
	}{
		{name: "path wins over detection", files: map[string]string{defparse.FileName: def, "docker/App.Dockerfile": "FROM scratch\n"}, flags: upFlags{port: 8080}, wantDocker: "docker/App.Dockerfile", wantSrc: srcDefFile},
		{name: "explicit dockerfile wins", files: map[string]string{defparse.FileName: def, "go.mod": "module x\n"}, flags: upFlags{dockerfile: "Other"}, wantDocker: "Other", wantSrc: srcFlag},
		{name: "missing file", files: map[string]string{defparse.FileName: def}, flags: upFlags{port: 8080}, wantErr: "is not a file"},
		{name: "lines refused", files: map[string]string{defparse.FileName: `{"schemaVersion":2,"dockerfileLines":["FROM alpine"]}`}, wantErr: "never writes a Dockerfile"},
		{name: "traversal", files: map[string]string{defparse.FileName: `{"schemaVersion":2,"dockerfilePath":"../x"}`}, wantErr: "inside the project"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			initRepo(t, root, remote)
			writeTree(t, root, tc.files)
			inf, err := inferUp(root, tc.flags, detectGitAt(root))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("inferUp: %v", err)
			}
			if inf.Flags.dockerfile != tc.wantDocker || inf.Sources["dockerfile"] != tc.wantSrc {
				t.Errorf("dockerfile = %q (%s), want %q (%s)", inf.Flags.dockerfile, inf.Sources["dockerfile"], tc.wantDocker, tc.wantSrc)
			}
		})
	}
}

func TestUpStaticGeneratorKeepsBuildCommand(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root, "https://example.com/a/b.git")
	writeTree(t, root, map[string]string{"hugo.toml": "title = 'x'\n"})
	inf, err := inferUp(root, upFlags{name: "blog"}, detectGitAt(root))
	if err != nil {
		t.Fatalf("inferUp: %v", err)
	}
	plan, err := inf.createPlan()
	if err != nil || plan.DeploySpec == nil {
		t.Fatalf("createPlan = %+v, %v, want a deploy spec", plan, err)
	}
	for _, svc := range plan.DeploySpec.Request.Services {
		if svc.Build.Command == "" || svc.Build.Command != inf.Stack.BuildCommand || svc.Build.Publish != inf.Stack.Publish {
			t.Errorf("build sent = %+v, want command %q publish %q", svc.Build, inf.Stack.BuildCommand, inf.Stack.Publish)
		}
		if err := spec.ValidateStaticBuild("blog", svc.Build.Type, svc.Build.Command, svc.Build.Publish, svc.Build.Path, nil); err != nil {
			t.Errorf("the server would refuse the build: %v", err)
		}
	}
}

func TestUpInferenceSaysWhyItDetected(t *testing.T) {
	root := t.TempDir()
	initRepo(t, root, "https://example.com/a/b.git")
	writeTree(t, root, map[string]string{"package.json": `{"dependencies":{"next":"15"},"scripts":{"start":"next start"}}`})
	inf, err := inferUp(root, upFlags{}, detectGitAt(root))
	if err != nil {
		t.Fatalf("inferUp: %v", err)
	}
	var out strings.Builder
	printUpInference(&out, "levelrail-cli", inf, false)
	if got := strings.Count(out.String(), "(detected: package.json lists next)"); got != 2 {
		t.Errorf("framework and port must say why, got %d:\n%s", got, out.String())
	}
}
