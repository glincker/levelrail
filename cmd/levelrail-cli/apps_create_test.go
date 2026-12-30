package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/spec"
)

func TestPlanFromFlags(t *testing.T) {
	tests := []struct {
		name     string
		flags    createFlags
		fileSpec *spec.Spec
		detected detectedGit
		wantErr  string // substring; empty means no error
		wantPlan func(t *testing.T, p createPlan)
	}{
		{
			name:    "no mode selected",
			flags:   createFlags{},
			wantErr: "specify one of",
		},
		{
			name:    "image and repo mutually exclusive",
			flags:   createFlags{image: "x:1", repo: "https://example.com/x.git"},
			wantErr: "mutually exclusive",
		},
		{
			name:    "existing image missing name",
			flags:   createFlags{image: "x:1", port: 3000},
			wantErr: "--name",
		},
		{
			name:    "existing image missing port",
			flags:   createFlags{image: "x:1", name: "web"},
			wantErr: "--port",
		},
		{
			name:  "existing image success",
			flags: createFlags{image: "registry.example.com/x:1", name: "web", port: 3000},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build != nil {
					t.Errorf("Build = %+v, want nil for existing-image path", p.Build)
				}
				want := appResource{Name: "web", Image: "registry.example.com/x:1", Port: 3000}
				if !reflect.DeepEqual(p.CreateBody, want) {
					t.Errorf("CreateBody = %+v, want %+v", p.CreateBody, want)
				}
			},
		},
		{
			name:  "existing image with pinned host port",
			flags: createFlags{image: "registry.example.com/x:1", name: "web", port: 3000, hostPort: 30001},
			wantPlan: func(t *testing.T, p createPlan) {
				want := appResource{Name: "web", Image: "registry.example.com/x:1", Port: 3000, HostPort: toHostPort(30001)}
				if !reflect.DeepEqual(p.CreateBody, want) {
					t.Errorf("CreateBody = %+v, want %+v", p.CreateBody, want)
				}
			},
		},
		{
			name:  "existing image with explicit bind address",
			flags: createFlags{image: "registry.example.com/x:1", name: "web", port: 3000, bindAddress: "public"},
			wantPlan: func(t *testing.T, p createPlan) {
				want := appResource{Name: "web", Image: "registry.example.com/x:1", Port: 3000, BindAddress: "public"}
				if !reflect.DeepEqual(p.CreateBody, want) {
					t.Errorf("CreateBody = %+v, want %+v", p.CreateBody, want)
				}
			},
		},
		{
			name:    "git-build flags missing image-repo",
			flags:   createFlags{repo: "https://example.com/x.git", name: "web", port: 3000},
			wantErr: "--image-repo",
		},
		{
			name:  "git-build flags success",
			flags: createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web", ref: "release"},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build == nil {
					t.Fatalf("Build = nil, want non-nil for git-build path")
				}
				wantBuild := buildTriggerRequest{RepoURL: "https://example.com/x.git", Ref: "release", ImageRepo: "levelrail/web", Build: buildTriggerRequestBuild{Type: spec.BuildDockerfile}}
				if !reflect.DeepEqual(*p.Build, wantBuild) {
					t.Errorf("Build = %+v, want %+v", *p.Build, wantBuild)
				}
				if p.CreateBody.Image != "levelrail/web:pending" {
					t.Errorf("CreateBody.Image = %q, want placeholder %q", p.CreateBody.Image, "levelrail/web:pending")
				}
			},
		},
		{
			name:  "git-build flags base directory",
			flags: createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web", ref: "release", baseDirectory: "apps/web"},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build == nil {
					t.Fatalf("Build = nil, want non-nil for git-build path")
				}
				if p.Build.Build.BaseDirectory != "apps/web" {
					t.Errorf("Build.BaseDirectory = %q, want %q", p.Build.Build.BaseDirectory, "apps/web")
				}
			},
		},
		{
			name:  "git-build flags build args",
			flags: createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web", ref: "release", buildArgs: map[string]string{"VERSION": "1.2.3"}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build == nil {
					t.Fatalf("Build = nil, want non-nil for git-build path")
				}
				want := map[string]string{"VERSION": "1.2.3"}
				if !reflect.DeepEqual(p.Build.Build.Args, want) {
					t.Errorf("Build.Args = %+v, want %+v", p.Build.Build.Args, want)
				}
			},
		},
		{
			name:    "git-build flags build args rejected for railpack",
			flags:   createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web", buildType: spec.BuildRailpack, buildArgs: map[string]string{"VERSION": "1.2.3"}},
			wantErr: "--build-arg is only meaningful",
		},
		{
			name:  "git-build flags railpack build type",
			flags: createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web", buildType: spec.BuildRailpack},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build == nil {
					t.Fatalf("Build = nil, want non-nil for git-build path")
				}
				wantBuild := buildTriggerRequest{RepoURL: "https://example.com/x.git", Ref: "main", ImageRepo: "levelrail/web", Build: buildTriggerRequestBuild{Type: spec.BuildRailpack}}
				if !reflect.DeepEqual(*p.Build, wantBuild) {
					t.Errorf("Build = %+v, want %+v", *p.Build, wantBuild)
				}
			},
		},
		{
			name:    "git-build flags unsupported build type rejected",
			flags:   createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web", buildType: spec.BuildStatic},
			wantErr: "not supported",
		},
		{
			name:     "git-build flags ref defaults to detected branch",
			flags:    createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web"},
			detected: detectedGit{Ref: "feature-branch"},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build.Ref != "feature-branch" {
					t.Errorf("Build.Ref = %q, want %q", p.Build.Ref, "feature-branch")
				}
			},
		},
		{
			name:  "git-build flags ref defaults to main with nothing detected",
			flags: createFlags{repo: "https://example.com/x.git", name: "web", port: 3000, imageRepo: "levelrail/web"},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build.Ref != "main" {
					t.Errorf("Build.Ref = %q, want %q", p.Build.Ref, "main")
				}
			},
		},
		{
			name:     "git-build flags repo auto-detected",
			flags:    createFlags{name: "web", port: 3000, imageRepo: "levelrail/web"},
			detected: detectedGit{RepoURL: "https://example.com/detected.git", Ref: "main"},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build == nil {
					t.Fatalf("Build = nil, want non-nil when a repo is auto-detected")
				}
				if p.Build.RepoURL != "https://example.com/detected.git" {
					t.Errorf("Build.RepoURL = %q, want auto-detected repo", p.Build.RepoURL)
				}
			},
		},
		{
			name:    "file mode with image is rejected",
			flags:   createFlags{file: "app.yaml", image: "x:1"},
			wantErr: "cannot be combined with --file",
		},
		{
			name:  "file mode single service, minimal",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
			}},
			detected: detectedGit{RepoURL: "https://example.com/detected.git", Ref: "main"},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.Name != "web" {
					t.Errorf("Name = %q, want service key %q", p.CreateBody.Name, "web")
				}
				if p.CreateBody.Port != 3000 {
					t.Errorf("Port = %d, want 3000", p.CreateBody.Port)
				}
				if p.Build.RepoURL != "https://example.com/detected.git" {
					t.Errorf("Build.RepoURL = %q, want auto-detected repo", p.Build.RepoURL)
				}
			},
		},
		{
			name:  "file mode multiple services requires --service",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web":    {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
				"worker": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 4000},
			}},
			wantErr: "declares 2 services",
		},
		{
			name:  "file mode --service selects among multiple",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", service: "worker"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web":    {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
				"worker": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 4000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.Name != "worker" || p.CreateBody.Port != 4000 {
					t.Errorf("CreateBody = %+v, want name=worker port=4000", p.CreateBody)
				}
			},
		},
		{
			name:  "file mode unknown --service",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", service: "ghost"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
			}},
			wantErr: "not found",
		},
		{
			name:  "file mode unrecognized build type rejected",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: "nixpacks"}, Port: 3000},
			}},
			wantErr: "only supports",
		},
		{
			name:  "file mode static build type success",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", ref: "main"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic, Path: "dist"}, Domains: []string{"site.example.com"}},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build != nil {
					t.Errorf("Build = %+v, want nil for the static path: static sites never go through POST /apps", p.Build)
				}
				if !reflect.DeepEqual(p.CreateBody, appResource{}) {
					t.Errorf("CreateBody = %+v, want zero value for the static path", p.CreateBody)
				}
				if p.DeploySpec == nil {
					t.Fatalf("DeploySpec = nil, want non-nil for the static path")
				}
				if p.DeploySpec.AppName != "site" || p.DeploySpec.ServiceKey != "site" {
					t.Errorf("DeploySpec.AppName/ServiceKey = %q/%q, want %q/%q", p.DeploySpec.AppName, p.DeploySpec.ServiceKey, "site", "site")
				}
				if p.DeploySpec.Request.SingleServiceName != "site" {
					t.Errorf("Request.SingleServiceName = %q, want %q (the app's own name, not deploy-spec's <app>-<service> pattern)", p.DeploySpec.Request.SingleServiceName, "site")
				}
				svc, ok := p.DeploySpec.Request.Services["site"]
				if !ok {
					t.Fatalf("Request.Services[%q] missing", "site")
				}
				if svc.Build.Type != spec.BuildStatic || svc.Build.Path != "dist" {
					t.Errorf("Request.Services[%q].Build = %+v, want type %q path %q", "site", svc.Build, spec.BuildStatic, "dist")
				}
				if len(svc.Domains) != 1 || svc.Domains[0] != "site.example.com" {
					t.Errorf("Request.Services[%q].Domains = %v, want [site.example.com]", "site", svc.Domains)
				}
				if p.DeploySpec.Request.RepoURL != "https://example.com/site.git" || p.DeploySpec.Request.Ref != "main" {
					t.Errorf("Request repo/ref = %q/%q, want %q/%q", p.DeploySpec.Request.RepoURL, p.DeploySpec.Request.Ref, "https://example.com/site.git", "main")
				}
			},
		},
		{
			name:  "file mode static build type derives name from --name over service key",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", name: "marketing-site"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.DeploySpec.AppName != "marketing-site" || p.DeploySpec.Request.SingleServiceName != "marketing-site" {
					t.Errorf("AppName/SingleServiceName = %q/%q, want both %q", p.DeploySpec.AppName, p.DeploySpec.Request.SingleServiceName, "marketing-site")
				}
			},
		},
		{
			name:  "file mode static build type requires repo",
			flags: createFlags{file: "app.yaml"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}},
			}},
			wantErr: "--repo is required",
		},
		{
			name:  "file mode static build type rejects --port",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", port: 8080},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}},
			}},
			wantErr: "--port",
		},
		{
			name:  "file mode static build type rejects --image-repo",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", imageRepo: "levelrail/site"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}},
			}},
			wantErr: "--image-repo",
		},
		{
			name:  "file mode static build type rejects --node-id",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", nodeIDSet: true, nodeID: "node-2"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}},
			}},
			wantErr: "--node-id",
		},
		{
			name:  "file mode static build type rejects --attach-database",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", attachDatabase: "main"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}},
			}},
			wantErr: "--attach-database",
		},
		{
			name:  "file mode static build type applies secret values",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/site.git", secrets: map[string]string{"API_KEY": "shh"}},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"site": {Build: spec.Build{Type: spec.BuildStatic}, Env: map[string]spec.EnvVar{
					"API_KEY": {Secret: true, Required: true},
				}},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				env, ok := p.DeploySpec.Request.Services["site"].Env["API_KEY"]
				if !ok {
					t.Fatalf("Services[site].Env[API_KEY] missing")
				}
				if env.Value != "shh" {
					t.Errorf("Env[API_KEY].Value = %q, want %q", env.Value, "shh")
				}
			},
		},
		{
			name:  "file mode railpack build type success",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildRailpack}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build == nil {
					t.Fatalf("Build = nil, want non-nil for the railpack path")
				}
				if p.Build.Build.Type != spec.BuildRailpack {
					t.Errorf("Build.Build.Type = %q, want %q", p.Build.Build.Type, spec.BuildRailpack)
				}
				if p.Build.Build.Path != "" {
					t.Errorf("Build.Build.Path = %q, want empty: railpack needs no Dockerfile path", p.Build.Build.Path)
				}
			},
		},
		{
			name:  "file mode image build type success",
			flags: createFlags{file: "app.yaml", port: 3000},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildImage, Image: "registry.example.com/org/web:v1"}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build != nil {
					t.Errorf("Build = %+v, want nil for the image path: no build is triggered", p.Build)
				}
				want := appResource{Name: "web", Image: "registry.example.com/org/web:v1", Port: 3000}
				if !reflect.DeepEqual(p.CreateBody, want) {
					t.Errorf("CreateBody = %+v, want %+v", p.CreateBody, want)
				}
			},
		},
		{
			name:  "file mode image build type forwards command",
			flags: createFlags{file: "app.yaml", port: 3000},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildImage, Image: "registry.example.com/org/web:v1"}, Port: 3000, Command: []string{"web", "--flag"}},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				want := []string{"web", "--flag"}
				if !reflect.DeepEqual(p.CreateBody.Command, want) {
					t.Errorf("CreateBody.Command = %v, want %v: app.yaml's command: must not be silently dropped", p.CreateBody.Command, want)
				}
			},
		},
		{
			name:  "file mode image build type forwards volumes",
			flags: createFlags{file: "app.yaml", port: 3000},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildImage, Image: "registry.example.com/org/web:v1"}, Port: 3000, Volumes: []spec.Volume{{Name: "data", Path: "/data"}}},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				want := []spec.Volume{{Name: "data", Path: "/data"}}
				if !reflect.DeepEqual(p.Volumes, want) {
					t.Errorf("Volumes = %+v, want %+v: app.yaml's volumes: must carry through for a post-create attach, not be silently dropped", p.Volumes, want)
				}
			},
		},
		{
			name:  "file mode dockerfile build type forwards volumes",
			flags: createFlags{file: "app.yaml", port: 3000, imageRepo: "levelrail/web"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, Volumes: []spec.Volume{{Name: "data", Path: "/data"}}},
			}},
			detected: detectedGit{RepoURL: "https://example.com/x.git"},
			wantPlan: func(t *testing.T, p createPlan) {
				want := []spec.Volume{{Name: "data", Path: "/data"}}
				if !reflect.DeepEqual(p.Volumes, want) {
					t.Errorf("Volumes = %+v, want %+v: app.yaml's volumes: must carry through for a post-create attach, not be silently dropped", p.Volumes, want)
				}
			},
		},
		{
			name:  "file mode image build type missing build.image rejected",
			flags: createFlags{file: "app.yaml"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildImage}, Port: 3000},
			}},
			wantErr: "no build.image set",
		},
		{
			name:  "file mode image build type does not require repo or image-repo",
			flags: createFlags{file: "app.yaml"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildImage, Image: "registry.example.com/org/web:v1"}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.Image != "registry.example.com/org/web:v1" {
					t.Errorf("CreateBody.Image = %q, want the build.image value passed straight through", p.CreateBody.Image)
				}
			},
		},
		{
			name:  "file mode secret env vars declare a name, not a literal",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {
					Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000,
					Env: map[string]spec.EnvVar{"API_KEY": {Secret: true}, "PLAIN": {Value: "v"}},
				},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if len(p.CreateBody.SecretEnv) != 1 || p.CreateBody.SecretEnv[0] != "API_KEY" {
					t.Errorf("CreateBody.SecretEnv = %v, want [API_KEY]", p.CreateBody.SecretEnv)
				}
				if _, ok := p.CreateBody.Env["API_KEY"]; ok {
					t.Errorf("CreateBody.Env = %v, must not carry a literal for a secret-declared var", p.CreateBody.Env)
				}
				if p.CreateBody.Env["PLAIN"] != "v" {
					t.Errorf("CreateBody.Env[PLAIN] = %q, want %q", p.CreateBody.Env["PLAIN"], "v")
				}
			},
		},
		{
			name:  "file mode from ref env vars fail loudly instead of being dropped",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {
					Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000,
					Env: map[string]spec.EnvVar{"DATABASE_URL": {From: "postgres.main.url"}},
				},
			}},
			wantErr: "databases: not applied by apps create",
		},
		{
			name:  "file mode databases section fails loudly",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{
				Databases: map[string]spec.Database{"main": {Engine: "postgres"}},
				Services:  map[string]spec.Service{"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000}},
			},
			wantErr: "databases.main (postgres)",
		},
		{
			name:  "file mode missing port and no --port flag",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}},
			}},
			wantErr: "no port set",
		},
		{
			name:  "file mode --port overrides spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", port: 9000},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.Port != 9000 {
					t.Errorf("Port = %d, want overridden 9000", p.CreateBody.Port)
				}
			},
		},
		{
			name:  "file mode host_port from spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, HostPort: 30001},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.HostPort == nil || *p.CreateBody.HostPort != 30001 {
					t.Errorf("HostPort = %v, want a pointer to 30001", p.CreateBody.HostPort)
				}
			},
		},
		{
			name:  "file mode --host-port overrides spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", hostPort: 40002},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, HostPort: 30001},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.HostPort == nil || *p.CreateBody.HostPort != 40002 {
					t.Errorf("HostPort = %v, want overridden pointer to 40002", p.CreateBody.HostPort)
				}
			},
		},
		{
			name:  "file mode bind_address from spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, BindAddress: "public"},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.BindAddress != "public" {
					t.Errorf("BindAddress = %q, want %q", p.CreateBody.BindAddress, "public")
				}
			},
		},
		{
			name:  "file mode --bind-address overrides spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", bindAddress: "10.0.0.5"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000, BindAddress: "public"},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.BindAddress != "10.0.0.5" {
					t.Errorf("BindAddress = %q, want overridden %q", p.CreateBody.BindAddress, "10.0.0.5")
				}
			},
		},
		{
			name:  "file mode missing image-repo",
			flags: createFlags{file: "app.yaml", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
			}},
			wantErr: "--image-repo",
		},
		{
			name:  "file mode missing repo with nothing detected",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile}, Port: 3000},
			}},
			wantErr: "--repo is required",
		},
		{
			name:  "file mode domains and env pass through",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {
					Build:   spec.Build{Type: spec.BuildDockerfile},
					Port:    3000,
					Domains: []string{"app.example.com"},
					Env:     map[string]spec.EnvVar{"FOO": {Value: "bar"}},
				},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if len(p.CreateBody.Domains) != 1 || p.CreateBody.Domains[0] != "app.example.com" {
					t.Errorf("Domains = %v, want [app.example.com]", p.CreateBody.Domains)
				}
				if p.CreateBody.Env["FOO"] != "bar" {
					t.Errorf("Env[FOO] = %q, want %q", p.CreateBody.Env["FOO"], "bar")
				}
			},
		},
		{
			name:  "file mode dockerfile build type forwards command",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {
					Build:   spec.Build{Type: spec.BuildDockerfile},
					Port:    3000,
					Command: []string{"node", "server.js"},
				},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				want := []string{"node", "server.js"}
				if !reflect.DeepEqual(p.CreateBody.Command, want) {
					t.Errorf("CreateBody.Command = %v, want %v: app.yaml's command: must not be silently dropped", p.CreateBody.Command, want)
				}
			},
		},
		{
			name:  "file mode resources and health translated",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {
					Build:     spec.Build{Type: spec.BuildDockerfile},
					Port:      3000,
					Resources: &spec.Resources{Memory: "512Mi", CPU: 0.5, SwapMemory: "1Gi", CPUSet: "0-1"},
					Health:    &spec.Health{Readiness: &spec.Probe{Path: "/healthz", Interval: "5s", Timeout: "2s", Failures: 3}, ReadyTimeout: "90s"},
				},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.CreateBody.Resources == nil {
					t.Fatalf("Resources = nil, want non-nil")
				}
				if p.CreateBody.Resources.MemoryBytes != 512*1024*1024 {
					t.Errorf("MemoryBytes = %d, want %d", p.CreateBody.Resources.MemoryBytes, 512*1024*1024)
				}
				if p.CreateBody.Resources.NanoCPUs != 500_000_000 {
					t.Errorf("NanoCPUs = %d, want 500000000", p.CreateBody.Resources.NanoCPUs)
				}
				if p.CreateBody.Resources.SwapMemoryBytes != 1024*1024*1024 {
					t.Errorf("SwapMemoryBytes = %d, want %d", p.CreateBody.Resources.SwapMemoryBytes, 1024*1024*1024)
				}
				if p.CreateBody.Resources.CPUSetCPUs != "0-1" {
					t.Errorf("CPUSetCPUs = %q, want %q", p.CreateBody.Resources.CPUSetCPUs, "0-1")
				}
				if p.CreateBody.Health == nil || p.CreateBody.Health.Readiness == nil {
					t.Fatalf("Health.Readiness = nil, want non-nil")
				}
				r := p.CreateBody.Health.Readiness
				if r.Path != "/healthz" || r.Interval != int64(5*1e9) || r.Timeout != int64(2*1e9) || r.Failures != 3 {
					t.Errorf("Readiness probe = %+v, want path=/healthz interval=5s timeout=2s failures=3", r)
				}
				if p.CreateBody.Health.ReadyTimeout != int64(90*time.Second) {
					t.Errorf("Health.ReadyTimeout = %d, want %d (90s)", p.CreateBody.Health.ReadyTimeout, int64(90*time.Second))
				}
			},
		},
		{
			name:  "file mode dockerfile path from spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile, Path: "docker/Dockerfile"}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build.Build.Path != "docker/Dockerfile" {
					t.Errorf("Build.Path = %q, want %q", p.Build.Build.Path, "docker/Dockerfile")
				}
			},
		},
		{
			name:  "file mode --dockerfile overrides spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", dockerfile: "Dockerfile.prod"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile, Path: "docker/Dockerfile"}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build.Build.Path != "Dockerfile.prod" {
					t.Errorf("Build.Path = %q, want overridden %q", p.Build.Build.Path, "Dockerfile.prod")
				}
			},
		},
		{
			name:  "file mode base directory from spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile, BaseDirectory: "apps/web"}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build.Build.BaseDirectory != "apps/web" {
					t.Errorf("Build.BaseDirectory = %q, want %q", p.Build.Build.BaseDirectory, "apps/web")
				}
			},
		},
		{
			name:  "file mode --base-directory overrides spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", baseDirectory: "apps/api"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile, BaseDirectory: "apps/web"}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				if p.Build.Build.BaseDirectory != "apps/api" {
					t.Errorf("Build.BaseDirectory = %q, want overridden %q", p.Build.Build.BaseDirectory, "apps/api")
				}
			},
		},
		{
			name:  "file mode build args from spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git"},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile, Args: map[string]string{"VERSION": "1.2.3"}}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				want := map[string]string{"VERSION": "1.2.3"}
				if !reflect.DeepEqual(p.Build.Build.Args, want) {
					t.Errorf("Build.Args = %+v, want %+v", p.Build.Build.Args, want)
				}
			},
		},
		{
			name:  "file mode --build-arg overrides spec",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", buildArgs: map[string]string{"VERSION": "9.9.9"}},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildDockerfile, Args: map[string]string{"VERSION": "1.2.3"}}, Port: 3000},
			}},
			wantPlan: func(t *testing.T, p createPlan) {
				want := map[string]string{"VERSION": "9.9.9"}
				if !reflect.DeepEqual(p.Build.Build.Args, want) {
					t.Errorf("Build.Args = %+v, want overridden %+v", p.Build.Build.Args, want)
				}
			},
		},
		{
			name:  "file mode build args rejected for railpack",
			flags: createFlags{file: "app.yaml", imageRepo: "levelrail/web", repo: "https://example.com/x.git", buildArgs: map[string]string{"VERSION": "1.2.3"}},
			fileSpec: &spec.Spec{Services: map[string]spec.Service{
				"web": {Build: spec.Build{Type: spec.BuildRailpack}, Port: 3000},
			}},
			wantErr: "--build-arg is only meaningful",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := planFromFlags(tt.flags, tt.fileSpec, tt.detected)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("err = nil, want error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %q, want it to contain %q", err.Error(), tt.wantErr)
				}
				if !errors.As(err, new(*validationError)) {
					t.Errorf("err type = %T, want *validationError", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
			if tt.wantPlan != nil {
				tt.wantPlan(t, plan)
			}
		})
	}
}

func TestParseMemoryBytes(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{in: "512Mi", want: 512 * 1024 * 1024},
		{in: "1Gi", want: 1024 * 1024 * 1024},
		{in: "0Mi", want: 0},
		{in: "", wantErr: true},
		{in: "512", wantErr: true},
		{in: "Mi", wantErr: true},
		{in: "512Ki", wantErr: true},
		{in: "512mi", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := parseMemoryBytes(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseMemoryBytes(%q) err = nil, want error", tt.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseMemoryBytes(%q) err = %v, want nil", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("parseMemoryBytes(%q) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestResolveRef(t *testing.T) {
	tests := []struct {
		name        string
		flagRef     string
		detectedRef string
		want        string
	}{
		{name: "flag wins", flagRef: "release", detectedRef: "feature", want: "release"},
		{name: "detected used when flag empty", flagRef: "", detectedRef: "feature", want: "feature"},
		{name: "main when both empty", flagRef: "", detectedRef: "", want: "main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveRef(tt.flagRef, tt.detectedRef); got != tt.want {
				t.Errorf("resolveRef(%q, %q) = %q, want %q", tt.flagRef, tt.detectedRef, got, tt.want)
			}
		})
	}
}

func TestPendingImageTag(t *testing.T) {
	if got, want := pendingImageTag("levelrail/web"), "levelrail/web:pending"; got != want {
		t.Errorf("pendingImageTag() = %q, want %q", got, want)
	}
}

func TestToHostPort(t *testing.T) {
	if got := toHostPort(0); got != nil {
		t.Errorf("toHostPort(0) = %v, want nil", got)
	}
	got := toHostPort(8080)
	if got == nil || *got != 8080 {
		t.Errorf("toHostPort(8080) = %v, want a pointer to 8080", got)
	}
}

func TestParseCreateFlags_AttachDatabase(t *testing.T) {
	var token, apiURL, profile string
	f, err := parseCreateFlags("levelrail", []string{
		"--name", "web", "--image", "img:v1", "--port", "3000",
		"--attach-database", "main",
		"--attach-database-env-var", "DB_URL",
		"--attach-database-field", "host",
	}, &strings.Builder{}, &token, &apiURL, &profile)
	if err != nil {
		t.Fatalf("parseCreateFlags() error = %v", err)
	}
	if f.attachDatabase != "main" {
		t.Errorf("attachDatabase = %q, want main", f.attachDatabase)
	}
	if f.attachDatabaseEnvVar != "DB_URL" {
		t.Errorf("attachDatabaseEnvVar = %q, want DB_URL", f.attachDatabaseEnvVar)
	}
	if f.attachDatabaseField != "host" {
		t.Errorf("attachDatabaseField = %q, want host", f.attachDatabaseField)
	}
}

// TestParseCreateFlags_NodeID guards the fs.Visit check between an omitted and an empty --node-id.
func TestParseCreateFlags_NodeID(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		wantNodeID    string
		wantNodeIDSet bool
	}{
		{
			name:          "omitted",
			args:          []string{"--name", "web", "--image", "img:v1", "--port", "3000"},
			wantNodeID:    "",
			wantNodeIDSet: false,
		},
		{
			name:          "explicit value",
			args:          []string{"--name", "web", "--image", "img:v1", "--port", "3000", "--node-id", "node_a"},
			wantNodeID:    "node_a",
			wantNodeIDSet: true,
		},
		{
			name:          "explicit empty string",
			args:          []string{"--name", "web", "--image", "img:v1", "--port", "3000", "--node-id", ""},
			wantNodeID:    "",
			wantNodeIDSet: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var token, apiURL, profile string
			f, err := parseCreateFlags("levelrail", tt.args, &strings.Builder{}, &token, &apiURL, &profile)
			if err != nil {
				t.Fatalf("parseCreateFlags() error = %v", err)
			}
			if f.nodeID != tt.wantNodeID || f.nodeIDSet != tt.wantNodeIDSet {
				t.Errorf("nodeID=%q nodeIDSet=%v, want nodeID=%q nodeIDSet=%v", f.nodeID, f.nodeIDSet, tt.wantNodeID, tt.wantNodeIDSet)
			}
		})
	}
}

func TestParseCreateFlags_BuildArg(t *testing.T) {
	var token, apiURL, profile string
	f, err := parseCreateFlags("levelrail", []string{
		"--name", "web", "--port", "3000", "--repo", "https://example.com/x.git", "--image-repo", "levelrail/web",
		"--build-arg", "VERSION=1.2.3",
		"--build-arg", "FEATURE_FLAG=on",
	}, &strings.Builder{}, &token, &apiURL, &profile)
	if err != nil {
		t.Fatalf("parseCreateFlags() error = %v", err)
	}
	want := map[string]string{"VERSION": "1.2.3", "FEATURE_FLAG": "on"}
	if !reflect.DeepEqual(f.buildArgs, want) {
		t.Errorf("buildArgs = %+v, want %+v", f.buildArgs, want)
	}
}

func TestParseCreateFlags_Secret(t *testing.T) {
	var token, apiURL, profile string
	f, err := parseCreateFlags("levelrail", []string{
		"--name", "web", "--port", "3000", "--image", "web:v1",
		"--secret", "API_KEY=sk-abc",
		"--secret", "DB_PASSWORD=hunter2",
	}, &strings.Builder{}, &token, &apiURL, &profile)
	if err != nil {
		t.Fatalf("parseCreateFlags() error = %v", err)
	}
	want := map[string]string{"API_KEY": "sk-abc", "DB_PASSWORD": "hunter2"}
	if !reflect.DeepEqual(f.secrets, want) {
		t.Errorf("secrets = %+v, want %+v", f.secrets, want)
	}
}

// TestRun_AppsCreate_SecretFlag covers the full "apps create --secret"
// path end to end: the value reaches POST /api/v1/apps's request body
// (CreateBody.Secrets) and is never echoed back on stdout.
func TestRun_AppsCreate_SecretFlag(t *testing.T) {
	var gotMethod string
	var gotBody appResource
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			gotMethod = r.Method
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "web:v1", Port: 8080, SecretEnv: []string{"API_KEY"}})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"apps", "create", "--name", "web", "--image", "web:v1", "--port", "8080",
		"--secret", "API_KEY=sk-abc", "--api-url", srv.URL, "--json",
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("POST /api/v1/apps was not observed")
	}
	if gotBody.Secrets["API_KEY"] != "sk-abc" {
		t.Errorf("request body Secrets = %v, want API_KEY=sk-abc", gotBody.Secrets)
	}
	if strings.Contains(stdout.String(), "sk-abc") {
		t.Errorf("stdout = %q, must never echo the secret value back", stdout.String())
	}
}

func TestRun_AppsCreate_PrintsDeployLogHint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res := appResource{Name: "web", Image: "web:v1", Port: 8080}
		if r.Method == http.MethodPost {
			res.DeployAttemptID = "dep_1"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	}))
	defer srv.Close()

	runCreate := func(extra ...string) (string, string) {
		var stdout, stderr bytes.Buffer
		args := append([]string{"apps", "create", "--name", "web", "--image", "web:v1", "--port", "8080", "--api-url", srv.URL}, extra...)
		if got := run("levelrail-cli-test", args, &stdout, &stderr, envMap()); got != exitOK {
			t.Fatalf("exit = %d, want %d (stderr=%q)", got, exitOK, stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	if _, stderr := runCreate(); !strings.Contains(stderr, "apps deploys logs web dep_1") {
		t.Errorf("stderr = %q, want the deploy log hint", stderr)
	}
	if stdout, _ := runCreate("--json"); !strings.Contains(stdout, `"deploy_attempt_id"`) {
		t.Errorf("stdout = %q, want deploy_attempt_id", stdout)
	}
}

func TestParseCreateFlags_VaultSecret(t *testing.T) {
	var token, apiURL, profile string
	f, err := parseCreateFlags("levelrail", []string{
		"--name", "web", "--port", "3000", "--image", "web:v1",
		"--vault-secret", "API_KEY=myapp/config#api_key",
	}, &strings.Builder{}, &token, &apiURL, &profile)
	if err != nil {
		t.Fatalf("parseCreateFlags() error = %v", err)
	}
	want := map[string]appVaultEnvRef{"API_KEY": {Path: "myapp/config", Key: "api_key"}}
	if !reflect.DeepEqual(f.vaultSecrets, want) {
		t.Errorf("vaultSecrets = %+v, want %+v", f.vaultSecrets, want)
	}
}

func TestParseCreateFlags_VaultSecret_Invalid(t *testing.T) {
	var token, apiURL, profile string
	_, err := parseCreateFlags("levelrail", []string{
		"--name", "web", "--port", "3000", "--image", "web:v1",
		"--vault-secret", "API_KEY=no-hash-separator",
	}, &strings.Builder{}, &token, &apiURL, &profile)
	if err == nil {
		t.Fatal("parseCreateFlags() error = nil, want an error for a value missing \"#field\"")
	}
}

// TestRun_AppsCreate_VaultSecretFlag checks the vault reference reaches VaultEnv and no secret value is sent.
func TestRun_AppsCreate_VaultSecretFlag(t *testing.T) {
	var gotMethod string
	var gotBody appResource
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			gotMethod = r.Method
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(appResource{
			Name: "web", Image: "web:v1", Port: 8080,
			VaultEnv: map[string]appVaultEnvRef{"API_KEY": {Path: "myapp/config", Key: "api_key"}},
		})
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{
		"apps", "create", "--name", "web", "--image", "web:v1", "--port", "8080",
		"--vault-secret", "API_KEY=myapp/config#api_key", "--api-url", srv.URL, "--json",
	}, &stdout, &stderr, envMap())
	if got != exitOK {
		t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, exitOK, stdout.String(), stderr.String())
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("POST /api/v1/apps was not observed")
	}
	if gotBody.VaultEnv["API_KEY"] != (appVaultEnvRef{Path: "myapp/config", Key: "api_key"}) {
		t.Errorf("request body VaultEnv = %v, want API_KEY={myapp/config api_key}", gotBody.VaultEnv)
	}
}

func TestParseCreateFlags_AttachDatabase_DefaultsEmpty(t *testing.T) {
	var token, apiURL, profile string
	f, err := parseCreateFlags("levelrail", []string{"--name", "web", "--image", "img:v1", "--port", "3000"}, &strings.Builder{}, &token, &apiURL, &profile)
	if err != nil {
		t.Fatalf("parseCreateFlags() error = %v", err)
	}
	if f.attachDatabase != "" || f.attachDatabaseEnvVar != "" || f.attachDatabaseField != "" {
		t.Errorf("attach-database fields = %+v, want all empty when the flag isn't passed", f)
	}
}

func TestToServiceResources_SwapBelowMemoryRejected(t *testing.T) {
	// Docker's MemorySwap is memory+swap combined, not swap on top of
	// memory, so a value below the memory limit is nonsensical. Mirrors
	// internal/deploy/translate.go's own toServiceResources test.
	_, err := toServiceResources(&spec.Resources{Memory: "512Mi", SwapMemory: "256Mi"})
	if err == nil {
		t.Fatal("toServiceResources() error = nil, want an error when swapMemory is below memory")
	}
}

func TestToServiceResources_SwapEqualToMemoryAccepted(t *testing.T) {
	got, err := toServiceResources(&spec.Resources{Memory: "512Mi", SwapMemory: "512Mi"})
	if err != nil {
		t.Fatalf("toServiceResources() error = %v, want nil (swap equal to memory means no swap, but is valid)", err)
	}
	if got.SwapMemoryBytes != 512*1024*1024 {
		t.Errorf("SwapMemoryBytes = %d, want %d", got.SwapMemoryBytes, 512*1024*1024)
	}
}

func TestTriggerCreatePlanBuild_DetectsFramework(t *testing.T) {
	tests := []struct {
		name               string
		presetFramework    string
		detectResponse     string
		wantSentFramework  string
		wantStderrContains string
	}{
		{
			name:               "detects and forwards when unset",
			detectResponse:     `{"provider":"node","framework_name":"Next.js","detected":true}`,
			wantSentFramework:  "Next.js",
			wantStderrContains: "apps deploys wait",
		},
		{
			name:               "not detected leaves it empty",
			detectResponse:     `{"detected":false}`,
			wantSentFramework:  "",
			wantStderrContains: "apps deploys wait",
		},
		{
			name:               "already set is never overridden",
			presetFramework:    "Go",
			detectResponse:     `{"provider":"node","framework_name":"Next.js","detected":true}`,
			wantSentFramework:  "Go",
			wantStderrContains: "apps deploys wait",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotBuildReq buildTriggerRequest
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == "/api/v1/build/detect":
					_, _ = w.Write([]byte(tt.detectResponse))
				case strings.HasSuffix(r.URL.Path, "/builds"):
					_ = json.NewDecoder(r.Body).Decode(&gotBuildReq)
					_ = json.NewEncoder(w).Encode(buildTriggerResponse{ID: "dep_1"})
				default:
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
			}))
			defer srv.Close()

			client := NewClient(srv.URL, "")
			plan := createPlan{
				Build: &buildTriggerRequest{
					RepoURL:           "https://example.com/x.git",
					Ref:               "main",
					DetectedFramework: tt.presetFramework,
				},
			}
			var stderr strings.Builder
			if _, err := triggerCreatePlanBuild(context.Background(), client, appResource{Name: "web"}, plan, &stderr, false); err != nil {
				t.Fatalf("triggerCreatePlanBuild() error = %v", err)
			}
			if gotBuildReq.DetectedFramework != tt.wantSentFramework {
				t.Errorf("sent detected_framework = %q, want %q", gotBuildReq.DetectedFramework, tt.wantSentFramework)
			}
			if !strings.Contains(stderr.String(), tt.wantStderrContains) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderrContains)
			}
		})
	}
}

// TestTriggerCreatePlanBuild_NilBuildIsNoop covers the existing-image
// path: no repo/ref to detect against, so no HTTP call is made at all.
func TestTriggerCreatePlanBuild_NilBuildIsNoop(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "")
	var stderr strings.Builder
	if _, err := triggerCreatePlanBuild(context.Background(), client, appResource{Name: "web"}, createPlan{}, &stderr, false); err != nil {
		t.Fatalf("triggerCreatePlanBuild() error = %v", err)
	}
	if called {
		t.Error("triggerCreatePlanBuild() made an HTTP call for a nil Build plan")
	}
}

// TestAttachPlanVolumes covers the follow-up PUT, since volumes are response-only on POST /apps.
func TestAttachPlanVolumes(t *testing.T) {
	var gotReq setAppVolumesRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/volumes") {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotReq)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(setAppVolumesResponse{Volumes: gotReq.Volumes})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "")
	volumes := []spec.Volume{{Name: "data", Path: "/data"}, {Name: "cache", Path: "/cache", ReadOnly: true}}
	var stderr strings.Builder
	if err := attachPlanVolumes(context.Background(), client, "web", volumes, &stderr, false); err != nil {
		t.Fatalf("attachPlanVolumes() error = %v", err)
	}
	want := []appVolumeResource{{Name: "data", ContainerPath: "/data"}, {Name: "cache", ContainerPath: "/cache"}}
	if !reflect.DeepEqual(gotReq.Volumes, want) {
		t.Errorf("sent volumes = %+v, want %+v", gotReq.Volumes, want)
	}
}

// TestAttachPlanVolumes_HostPathRejected checks hostPath mounts error out, since PUT has no field for them.
func TestAttachPlanVolumes_HostPathRejected(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "")
	volumes := []spec.Volume{{Name: "data", Path: "/data", HostPath: "/srv/data"}}
	var stderr strings.Builder
	err := attachPlanVolumes(context.Background(), client, "web", volumes, &stderr, false)
	if err == nil || !strings.Contains(err.Error(), "hostPath") {
		t.Fatalf("attachPlanVolumes() error = %v, want a hostPath-related error", err)
	}
	if called {
		t.Error("attachPlanVolumes() made an HTTP call for a rejected hostPath volume")
	}
}

func TestApplyCreateHealth(t *testing.T) {
	var f createFlags
	f.readiness.which, f.liveness.which = "readiness", "liveness"
	var body appResource
	if err := applyCreateHealth(f, &body, false); err != nil || body.Health != nil {
		t.Fatalf("no flags: err=%v health=%v, want untouched", err, body.Health)
	}
	f.readiness.path, f.liveness.preset, f.readyTimeout = "/ready", "healthz", "90s"
	if err := applyCreateHealth(f, &body, false); err != nil {
		t.Fatal(err)
	}
	if body.Health.Readiness == nil || body.Health.Readiness.Path != "/ready" {
		t.Errorf("readiness = %+v", body.Health.Readiness)
	}
	if body.Health.Liveness == nil || body.Health.Liveness.Path != "/healthz" || body.Health.Liveness.Failures != 3 {
		t.Errorf("liveness = %+v, want healthz preset with 3 failures", body.Health.Liveness)
	}
	if body.Health.ReadyTimeout != int64(90*time.Second) {
		t.Errorf("ReadyTimeout = %d", body.Health.ReadyTimeout)
	}
	if err := applyCreateHealth(f, &body, true); err == nil {
		t.Error("static site accepted health flags")
	}
	f.readiness.path, f.readiness.preset = "", "nope"
	if err := applyCreateHealth(f, &body, false); err == nil {
		t.Error("unknown preset accepted")
	}
}

func TestNormalizeRepoURL(t *testing.T) {
	cases := map[string]string{
		"ssh://git@github.com/org/repo.git":      "https://github.com/org/repo.git",
		"ssh://git@git.example.com:2222/org/app": "https://git.example.com/org/app",
		"git@github.com:org/repo.git":            "https://github.com/org/repo.git",
		"git://github.com/org/repo":              "https://github.com/org/repo",
		"git@gitlab.com:group/sub/app.git":       "https://gitlab.com/group/sub/app.git",
		"ssh://git@ssh.github.com:443/org/repo":  "https://github.com/org/repo",
		"myalias:org/repo":                       "myalias:org/repo",
		"https://github.com/org/repo":            "https://github.com/org/repo",
		"":                                       "",
	}
	for in, want := range cases {
		if got := normalizeRepoURL(in); got != want {
			t.Errorf("normalizeRepoURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlanFromFlags_SSHRepoKeepsScheme(t *testing.T) {
	plan, err := planFromFlags(createFlags{name: "web", repo: "ssh://git@github.com/org/web.git", imageRepo: "reg/web", port: 8080}, nil, detectedGit{})
	if err != nil {
		t.Fatalf("planFromFlags() error = %v", err)
	}
	if got := plan.Build.RepoURL; got != "ssh://git@github.com/org/web.git" {
		t.Errorf("repo url = %q", got)
	}
}

func TestRun_AppsCreate_PrintsNextAddressCommand(t *testing.T) {
	for _, tc := range []struct {
		domains []string
		want    string
	}{
		{[]string{"web.example.com"}, "apps urls web"},
		{nil, "domains add web DOMAIN"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(appResource{Name: "web", Image: "web:v1", Port: 8080, Domains: tc.domains})
		}))
		var stdout, stderr bytes.Buffer
		args := []string{"apps", "create", "--name", "web", "--image", "web:v1", "--port", "8080", "--api-url", srv.URL}
		got := run("levelrail-cli-test", args, &stdout, &stderr, envMap())
		srv.Close()
		if got != exitOK || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("exit = %d, stderr = %q, want %q", got, stderr.String(), tc.want)
		}
	}
}
