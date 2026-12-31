package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// builtImages is a builder and an inspector: every build succeeds and has a local image ID.
type builtImages struct{}

func (builtImages) Build(_ context.Context, req build.Request, _ func(build.ProgressEvent)) (*build.Result, error) {
	return &build.Result{Tag: req.Tag}, nil
}

func (builtImages) BuildRailpack(context.Context, build.RailpackRequest, func(build.ProgressEvent)) (*build.Result, error) {
	panic("not used")
}

func (builtImages) InspectImageID(context.Context, string) (string, error) {
	return "sha256:" + strings.Repeat("a", 64), nil
}

func enforceRule(rule string, values ...string) policy.Set {
	return policy.Set{rule: {Mode: policy.ModeEnforce, Values: values}}
}

// The main image of a spec deploy takes the policy gate of an image deploy, built images included.
func TestSpecDeployGatesMainImage(t *testing.T) {
	pinned := "docker.io/acme/web:1@sha256:" + strings.Repeat("b", 64)
	vol := []store.ServiceVolume{{Name: store.ServiceVolumeName("web", "data"), ContainerPath: "/data"}}
	prebuilt := func(image string) spec.Build { return spec.Build{Type: spec.BuildImage, Image: image} }
	built := spec.Build{Type: spec.BuildDockerfile}
	for name, tc := range map[string]struct {
		rules   policy.Set
		scope   string
		stored  *store.DesiredService
		build   spec.Build
		preview bool
		refuse  []string
	}{
		"new app, org registry rule":     {rules: enforceRule(policy.RuleAllowedRegistries, "ghcr.io"), scope: policy.ScopeOrg, build: prebuilt("evil.example.com/x:1"), refuse: []string{"not on the allowed list", "Push the image to one of: ghcr.io"}},
		"new app, project registry rule": {rules: enforceRule(policy.RuleAllowedRegistries, "ghcr.io"), scope: policy.ScopeProject, build: prebuilt("evil.example.com/x:1"), refuse: []string{"not on the allowed list"}},
		"allowed registry":               {rules: enforceRule(policy.RuleAllowedRegistries, "ghcr.io"), scope: policy.ScopeOrg, build: prebuilt("ghcr.io/a/web:1")},
		"declared latest tag":            {rules: enforceRule(policy.RuleForbidLatestTag), scope: policy.ScopeOrg, build: prebuilt("ghcr.io/a/web:latest"), refuse: []string{"latest tag", "Pin the image"}},
		"warn only":                      {rules: policy.Set{policy.RuleRequireReadiness: {Mode: policy.ModeWarn}}, scope: policy.ScopeOrg, build: prebuilt("ghcr.io/a/web:1")},
		"built, app rule":                {rules: enforceRule(policy.RuleRequireReadiness), scope: policy.ScopeOrg, build: built, refuse: []string{"no readiness probe", "Add a readiness probe"}},
		"built, registry rule":           {rules: enforceRule(policy.RuleAllowedRegistries, "ghcr.io"), scope: policy.ScopeOrg, build: built, refuse: []string{"This image was built on this server"}},
		"release that already runs":      {rules: enforceRule(policy.RuleAllowedRegistries, "ghcr.io"), scope: policy.ScopeOrg, stored: &store.DesiredService{Image: pinned}, build: prebuilt(pinned)},
		"saved data without a backup":    {rules: enforceRule(policy.RuleRequireBackup), scope: policy.ScopeOrg, stored: &store.DesiredService{Image: "ghcr.io/a/web:1", Volumes: vol}, build: prebuilt("ghcr.io/a/web:2"), refuse: []string{"Create a backup"}},
		"rebuild of the same tag":        {rules: enforceRule(policy.RuleAllowedRegistries, "ghcr.io"), scope: policy.ScopeOrg, stored: &store.DesiredService{Image: "web:" + builtTag, ImageID: "sha256:" + strings.Repeat("e", 64)}, build: built, refuse: []string{"This image was built on this server"}},
		"preview has no data":            {rules: enforceRule(policy.RuleRequireBackup), scope: policy.ScopeOrg, stored: &store.DesiredService{Image: "ghcr.io/a/web:1", Volumes: vol}, build: prebuilt("ghcr.io/a/web:2"), preview: true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			ctx := t.Context()
			if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1"}); err != nil {
				t.Fatal(err)
			}
			if tc.stored != nil {
				tc.stored.Name, tc.stored.Port = "web", 3000
				if err := db.SaveDesiredService(ctx, *tc.stored); err != nil {
					t.Fatal(err)
				}
			}
			id := policy.OrgScopeID
			if tc.scope == policy.ScopeProject {
				id = "p1"
			}
			if err := db.SetDeployPolicy(ctx, tc.scope, id, tc.rules, "test"); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			p := deploy.New(builtImages{}, db, deploy.WithImageInspector(builtImages{}))
			p.SetPolicyAdmitter(rt)
			parent := ""
			if tc.preview {
				parent = "prod"
			}
			_, err := p.Deploy(ctx, deploy.Request{ServiceName: "web", Service: spec.Service{Port: 3000, Build: tc.build}, SourceDir: dir,
				CommitSHA: builtTag, ImageRepo: "web", ProjectID: "p1", Preview: tc.preview, PreviewParent: parent}, nil)
			if len(tc.refuse) == 0 {
				if err != nil {
					t.Fatalf("Deploy() error = %v", err)
				}
				return
			}
			for _, want := range append(tc.refuse, "blocked by deploy policy") {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("Deploy() error = %v, want %q", err, want)
				}
			}
			row, gerr := db.GetDesiredService(ctx, "web")
			if tc.stored == nil && gerr == nil || tc.stored != nil && (gerr != nil || row.Image != tc.stored.Image) {
				t.Fatalf("a refused deploy was saved: %+v, %v", row, gerr)
			}
		})
	}
}

// An app with no row yet still obeys the signature policy of the project it is created in.
func TestSpecDeployNewAppObeysProjectSignature(t *testing.T) {
	image := "registry.example.com/team/app@sha256:" + strings.Repeat("c", 64)
	for project, refused := range map[string]bool{"p-enforce": true, "p-other": false} {
		db := openTestDB(t)
		gate := imagesig.Gate{Registry: downRegistry, Policy: func(ctx context.Context, _ string) (string, []string, error) {
			if imagesig.ProjectIDFrom(ctx) == "p-enforce" {
				return imagesig.ModeEnforce, nil, nil
			}
			return "", nil, nil
		}}
		p := deploy.New(nil, db, deploy.WithImageSignature(gate))
		_, err := p.Deploy(t.Context(), deploy.Request{ServiceName: "fresh", ProjectID: project,
			Service: spec.Service{Port: 3000, Build: spec.Build{Type: spec.BuildImage, Image: image}}}, nil)
		if (err != nil) != refused || refused && !strings.Contains(err.Error(), "Sign the image") {
			t.Fatalf("%s: Deploy() error = %v, refused want %v", project, err, refused)
		}
		if _, gerr := db.GetDesiredService(t.Context(), "fresh"); (gerr != nil) != refused {
			t.Fatalf("%s: saved row = %v", project, gerr)
		}
	}
}

// The first deploy of a preview is judged by the rules of the preview environment, not the project default.
func TestSpecDeployPreviewObeysPreviewEnvironment(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := t.Context()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1"}); err != nil {
		t.Fatal(err)
	}
	prod := store.DesiredService{Name: "prod", Image: "ghcr.io/a/web:1", Port: 3000, ProjectID: "p1"}
	if err := db.SaveDesiredService(ctx, prod); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: previewTierEnvironmentID("prod"), ProjectID: "p1", Name: "Preview"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployPolicy(ctx, policy.ScopeEnvironment, previewTierEnvironmentID("prod"), enforceRule(policy.RuleAllowedRegistries, "registry.example.com"), "test"); err != nil {
		t.Fatal(err)
	}
	p := deploy.New(nil, db)
	p.SetPolicyAdmitter(rt)
	req := deploy.Request{ServiceName: "prod-pr-1", ProjectID: "p1", Preview: true, Stored: &prod,
		Service: spec.Service{Port: 3000, Build: spec.Build{Type: spec.BuildImage, Image: "ghcr.io/a/web:2"}}}
	if _, err := p.Deploy(ctx, req, nil); err == nil || !strings.Contains(err.Error(), "not on the allowed list") {
		t.Fatalf("preview deploy = %v, want the preview environment's rule", err)
	}
	req.Stored = nil
	if _, err := p.Deploy(ctx, req, nil); err == nil || !strings.Contains(err.Error(), "belongs to is unknown") {
		t.Fatalf("preview with no known app = %v, want a refusal", err)
	}
	req.Preview, req.ServiceName = false, "other"
	if _, err := p.Deploy(ctx, req, nil); err != nil {
		t.Fatalf("an app outside the preview environment = %v", err)
	}
}

// A spec deploy is judged by the content its tag resolves to, not by what the tag held last time.
func TestSpecDeployJudgesLicensesOfResolvedContent(t *testing.T) {
	for name, tc := range map[string]struct {
		tagged, content string
		refused         bool
	}{
		"tag moved to clean content":   {refusedSBOM, cleanSBOM, false},
		"tag moved to refused content": {cleanSBOM, refusedSBOM, true},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, _, digest := newMovedTagRouter(t, tc.tagged, tc.content)
			p := deploy.New(nil, db, deploy.WithImageResolver(stubResolver{digest: digest}))
			p.SetPolicyAdmitter(rt)
			_, err := p.Deploy(t.Context(), deploy.Request{ServiceName: "web",
				Service: spec.Service{Port: 80, Build: spec.Build{Type: spec.BuildImage, Image: "nginx:2"}}}, nil)
			if (err != nil) != tc.refused || tc.refused && !strings.Contains(err.Error(), "GPL-3.0") {
				t.Fatalf("Deploy() error = %v, want refused %v", err, tc.refused)
			}
		})
	}
}

func TestSpecDeployRefusesImageBuiltForAnotherApp(t *testing.T) {
	rt, db := newTestRouter(t)
	seedBuiltApp(t, db)
	p := deploy.New(nil, db)
	p.SetPolicyAdmitter(rt)
	_, err := p.Deploy(t.Context(), deploy.Request{ServiceName: "web",
		Service: spec.Service{Port: 3000, Build: spec.Build{Type: spec.BuildImage, Image: "built:" + builtTag}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "built on this server for another app") {
		t.Fatalf("Deploy() error = %v", err)
	}
	if _, err := db.GetDesiredService(t.Context(), "web"); err == nil {
		t.Fatal("a refused deploy was saved")
	}
}
