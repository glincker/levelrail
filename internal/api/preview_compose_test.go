package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const previewStackFile = `services:
  web:
    image: nginx:1.27
    ports: ["8080:80"]
    environment:
      FROM_PROD: ${PROD_VALUE:-none}
      WHERE: ${PREVIEW_BRANCH:-none}
  db:
    image: postgres:16
    volumes: ["data:/var/lib/postgresql/data"]
volumes:
  data: {}
`

func stackPullRequest(t *testing.T, rt *Router, gs store.GitSource, action string) (int, string) {
	t.Helper()
	return rt.processGitPushWebhookPayload(context.Background(), "stack", gs,
		githubPullRequestBody(action, 7, "sha1", "main"), http.Header{"X-Github-Event": []string{"pull_request"}})
}

func enableStackPreviews(t *testing.T, db *store.DB, gs *store.GitSource) {
	t.Helper()
	ctx := context.Background()
	// The password gate is shared preview code; this router has no secret store for it.
	if err := db.SavePreviewAppSettings(ctx, store.PreviewAppSettings{AppName: "stack", OnLimit: store.PreviewOnLimitEvictOldest}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourcePreviewEnabled(ctx, "stack", true); err != nil {
		t.Fatal(err)
	}
	gs.PreviewEnabled = true
}

func TestComposePreviewIsIsolatedAndTornDown(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(previewStackFile), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	web, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil {
		t.Fatal(err)
	}
	web.Env = map[string]string{"PROD_VALUE": "prod-value-not-real"}
	web.Domains = []string{"stack.example.com"}
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatal(err)
	}
	if err := db.SetGitSourcePreviewEnabled(ctx, "stack", true); err != nil {
		t.Fatal(err)
	}
	gs.PreviewEnabled = true
	enableStackPreviews(t, db, &gs)
	ing, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ing.PrimaryDomain = "example.com"
	if err := db.UpdateIngressSettings(ctx, ing); err != nil {
		t.Fatal(err)
	}
	rt.builder = &sequencedBuilder{db: db}

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK {
		t.Fatalf("open = %d %q", status, msg)
	}
	got, err := db.ListServicesByApp(ctx, "stack-pr-7")
	if err != nil || len(got) != 2 {
		t.Fatalf("preview services = %+v, %v", got, err)
	}
	for _, s := range got {
		if public := s.Name == "stack-pr-7-web"; public != (len(s.Domains) == 1) || (public && s.Domains[0] == "stack.example.com") {
			t.Errorf("%s domains = %v, want only web on a preview host", s.Name, s.Domains)
		}
		if len(s.PublishedPorts) != 0 {
			t.Errorf("%s publishes a host port: %+v", s.Name, s.PublishedPorts)
		}
		if s.Resources == nil || s.Resources.MemoryBytes <= 0 || s.Resources.NanoCPUs <= 0 {
			t.Errorf("%s has no resource ceiling: %+v", s.Name, s.Resources)
		}
		for _, v := range s.Volumes {
			if !strings.HasPrefix(v.Name, "app-stack-pr-7-") {
				t.Errorf("%s mounts a volume outside the preview: %q", s.Name, v.Name)
			}
		}
		for k, v := range s.Env {
			if strings.Contains(v, "prod-value") {
				t.Errorf("%s got production env %s", s.Name, k)
			}
		}
	}

	if status, msg := stackPullRequest(t, rt, gs, "closed"); status != http.StatusOK {
		t.Fatalf("close = %d %q", status, msg)
	}
	if left, _ := db.ListServicesByApp(ctx, "stack-pr-7"); len(left) != 0 {
		t.Fatalf("services left after close: %+v", left)
	}
	if prod, _ := db.ListServicesByApp(ctx, "stack"); len(prod) != 1 {
		t.Fatalf("production services = %+v", prod)
	}
}

func TestComposePreviewKeepsParentProjectWithoutSharedEnv(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sm := secrets.NewManager(db, mk)
	rt.composeSecrets = sm
	body := "services:\n  web:\n    image: nginx:1.27\n    environment:\n      KEY: ${SERVICE_PASSWORD_APP}\n"
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	if err := db.SaveProject(ctx, store.Project{ID: "proj_a", Name: "a", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "stack-web", "proj_a"); err != nil {
		t.Fatal(err)
	}
	enableStackPreviews(t, db, &gs)
	rt.builder = &sequencedBuilder{db: db}

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status != http.StatusOK {
		t.Fatalf("open = %d %q", status, msg)
	}
	got, err := db.GetDesiredService(ctx, "stack-pr-7-web")
	if err != nil {
		t.Fatal(err)
	}
	if got.ProjectID != "proj_a" || got.Labels[spec.NoSharedEnvLabel] == "" {
		t.Fatalf("project = %q, labels = %v", got.ProjectID, got.Labels)
	}
	if _, err := sm.Resolve(ctx, "stack-pr-7-web", "KEY"); err != nil {
		t.Fatalf("generated secret missing: %v", err)
	}

	if status, msg := stackPullRequest(t, rt, gs, "closed"); status != http.StatusOK {
		t.Fatalf("close = %d %q", status, msg)
	}
	for ns, key := range map[string]string{"stack-pr-7-web": "KEY", "stack-pr-7": composeSecretStorageKey("PASSWORD", "APP")} {
		if _, err := sm.Resolve(ctx, ns, key); err == nil {
			t.Errorf("secret %s/%s survived teardown", ns, key)
		}
	}
}

func TestComposeParentProjectRefusesMixed(t *testing.T) {
	rt := &Router{}
	if _, err := rt.composeParentProject([]store.DesiredService{{ProjectID: "a"}, {}}); err == nil {
		t.Fatal("mixed projects accepted")
	}
}

func TestComposeRefusesAssembledProviderRef(t *testing.T) {
	rt, db := newTestRouterWithComposeSecrets(t)
	tok := seedMatrixToken(t, db, "dep1", []string{AbilityDeploy})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/shop/compose",
		strings.NewReader("services:\n  web:\n    image: nginx:1.27\n    environment:\n      KEY: doppler://prod/${SERVICE_USER_A}\n"))
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "secret provider reference") {
		t.Fatalf("deploy = %d %s", rec.Code, rec.Body.String())
	}
}

func TestComposePreviewCapsTotals(t *testing.T) {
	two := []store.DesiredService{{Name: "p-a"}, {Name: "p-b"}}
	for name, p := range map[string]*composePreview{
		"services": {name: "p", maxServices: 1},
		"memory":   {name: "p", memory: 2 * bytesPerMiB, cpu: 1, maxMemory: 3 * bytesPerMiB},
		"cpu":      {name: "p", cpu: 1, maxNanoCPUs: 1500 * nanoCPUsPerMilli},
	} {
		if err := p.shape(slices.Clone(two)); err == nil {
			t.Errorf("%s cap not enforced", name)
		}
	}
}

func TestComposePreviewDropsFixedNetworks(t *testing.T) {
	f, err := compose.Parse([]byte("services:\n  web:\n    image: web:1\n    networks:\n      lan:\n        ipv4_address: 172.28.5.10\n        aliases: [front]\nnetworks:\n  lan:\n    ipam:\n      config:\n        - subnet: 172.28.5.0/24\n"))
	if err != nil {
		t.Fatal(err)
	}
	(&composePreview{name: "stack-pr-7", public: "web"}).prepareFile(f)
	services, _, err := compose.ToDesiredServices("stack-pr-7", f)
	if err != nil {
		t.Fatal(err)
	}
	n := services[0].Runtime.Networks
	if len(n) != 1 || n[0].Subnet != "" || n[0].IPv4Address != "" || len(n[0].Aliases) != 1 {
		t.Errorf("preview networks = %+v, want only the alias", n)
	}
}

func TestComposePreviewRefusesHostMount(t *testing.T) {
	p := &composePreview{name: "stack-pr-7", public: "web"}
	err := p.shape([]store.DesiredService{{Name: "stack-pr-7-web", BindMounts: []store.ServiceBindMount{{HostPath: "/etc", ContainerPath: "/x"}}}})
	if err == nil {
		t.Fatal("host mount accepted in a preview")
	}
}

func TestComposePreviewRefusedDeployKeepsForeignSecrets(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	sm := secrets.NewManager(db, mk)
	rt.composeSecrets = sm
	body := "services:\n  web:\n    image: nginx:1.27\n    environment:\n      KEY: ${SERVICE_PASSWORD_APP}\n"
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	enableStackPreviews(t, db, &gs)
	// Another owner holds both a secret under a colliding name and the preview's host.
	if err := sm.SetValue(ctx, "stack-pr-7", "OTHER", "kept-value"); err != nil {
		t.Fatal(err)
	}
	ing, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ing.PrimaryDomain = "example.com"
	if err := db.UpdateIngressSettings(ctx, ing); err != nil {
		t.Fatal(err)
	}
	web, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil {
		t.Fatal(err)
	}
	web.Domains = []string{"stack.example.com"}
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "holder", Image: "img:v1", Port: 80, Domains: []string{"pr-7.stack.example.com"}}); err != nil {
		t.Fatal(err)
	}
	rt.builder = &sequencedBuilder{db: db}

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status == http.StatusOK {
		t.Fatalf("open = %d %q, want a refused deploy", status, msg)
	}
	if v, err := sm.Resolve(ctx, "stack-pr-7", "OTHER"); err != nil || v != "kept-value" {
		t.Fatalf("foreign secret = %q, %v", v, err)
	}
	for ns, key := range map[string]string{"stack-pr-7-web": "KEY", "stack-pr-7": composeSecretStorageKey("PASSWORD", "APP")} {
		if _, err := sm.Resolve(ctx, ns, key); err == nil {
			t.Errorf("secret %s/%s left by the refused deploy", ns, key)
		}
	}
}

func TestAppUpdateKeepsReservedLabels(t *testing.T) {
	rt, db, cookie, _, _ := newComposeGitRouter(t)
	ctx := context.Background()
	svc := store.DesiredService{Name: "marked", Image: "img:v1", Port: 80, Labels: map[string]string{spec.NoSharedEnvLabel: "true"}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	for _, labels := range []string{"", `,"labels":{}`, `,"labels":{"team":"a"}`, `,"labels":{"` + spec.NoSharedEnvLabel + `":"true"}`} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/marked", `{"image":"img:v1","port":80`+labels+`}`))
		got, err := db.GetDesiredService(ctx, "marked")
		if rec.Code != http.StatusOK || err != nil || got.Labels[spec.NoSharedEnvLabel] != "true" {
			t.Fatalf("labels %q: %d %s, stored %v", labels, rec.Code, rec.Body.String(), got.Labels)
		}
	}
}

// failingComposeSaver fails the second service save, after the first one is live.
type failingComposeSaver struct {
	AppComposeStore
	saves int
}

func (f *failingComposeSaver) SaveDesiredService(ctx context.Context, svc store.DesiredService) error {
	if f.saves++; f.saves > 1 {
		return errors.New("save failed")
	}
	return f.AppComposeStore.SaveDesiredService(ctx, svc)
}

func TestComposePreviewFailedFirstDeployLeavesNothing(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(previewStackFile), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	enableStackPreviews(t, db, &gs)
	rt.builder = &sequencedBuilder{db: db}
	saver := &failingComposeSaver{AppComposeStore: rt.appCompose}
	rt.appCompose = saver

	if status, msg := stackPullRequest(t, rt, gs, "opened"); status == http.StatusOK || saver.saves != 2 {
		t.Fatalf("open = %d %q after %d saves, want a failure on the second", status, msg, saver.saves)
	}
	if left, err := db.ListServicesByApp(context.Background(), "stack-pr-7"); err != nil || len(left) != 0 {
		t.Fatalf("services left running: %+v, %v", left, err)
	}
}

func TestComposePreviewForkGetsNoRegistryMatch(t *testing.T) {
	for _, tc := range []struct{ fork, allow, want bool }{{true, false, true}, {true, true, false}, {false, false, false}} {
		rt, db, cookie, _, repo := newComposeGitRouter(t)
		ctx := context.Background()
		gs := connectStack(t, rt, db, cookie)
		vars := previewEnvVars{PRNumber: 7, Fork: tc.fork, Policy: store.PreviewAppSettings{AppName: "stack", AllowForkSecrets: tc.allow}}
		if _, _, err := rt.deployPreviewCompose(ctx, "stack", "stack-pr-7", gs, repo, "", vars); err != nil {
			t.Fatal(err)
		}
		got, err := db.ListServicesByApp(ctx, "stack-pr-7")
		if err != nil || len(got) == 0 {
			t.Fatalf("services = %+v, %v", got, err)
		}
		for _, s := range got {
			if blocked := s.Labels[spec.NoRegistryMatchLabel] != ""; blocked != tc.want {
				t.Errorf("fork=%v allow=%v: %s blocked = %v, want %v", tc.fork, tc.allow, s.Name, blocked, tc.want)
			}
		}
	}
}

func TestComposePreviewMigratesInThePublicService(t *testing.T) {
	rt, db, cookie, _, repo := newComposeGitRouter(t)
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(repo, "docker", "compose.yml"), []byte(previewStackFile), 0o600); err != nil {
		t.Fatal(err)
	}
	gs := connectStack(t, rt, db, cookie)
	vars := previewEnvVars{PRNumber: 7, Policy: store.PreviewAppSettings{AppName: "stack"}}
	if _, public, err := rt.deployPreviewCompose(ctx, "stack", "stack-pr-7", gs, repo, "", vars); err != nil || public != "" {
		t.Fatalf("public = %q, %v, want none for a stack without a domain", public, err)
	}
	web, err := db.GetDesiredService(ctx, "stack-web")
	if err != nil {
		t.Fatal(err)
	}
	web.Domains = []string{"stack.example.com"}
	if err := db.SaveDesiredService(ctx, *web); err != nil {
		t.Fatal(err)
	}
	if _, public, err := rt.deployPreviewCompose(ctx, "stack", "stack-pr-7", gs, repo, "", vars); err != nil || public != "stack-pr-7-web" {
		t.Fatalf("public = %q, %v, want stack-pr-7-web", public, err)
	}
	s := store.DefaultPreviewAppSettings("stack")
	s.MigrateCommand = "true"
	if note, err := rt.runPreviewMigrate(ctx, "", s, false); err != nil || !strings.Contains(note, "skipped") {
		t.Fatalf("no public service = %q, %v, want a skip note", note, err)
	}
}
