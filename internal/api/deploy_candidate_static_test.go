package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const liveStaticCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

// newStaticCandidateRouter has the static site "web", live from liveStaticCommit, and a connected
// repository whose next commit is sha. The real pipeline builds it.
func newStaticCandidateRouter(t *testing.T) (rt *Router, db *store.DB, root, sha string) {
	t.Helper()
	rt, db = newCandidateRouter(t)
	sha = connectCandidateSource(t, rt, db, nil)
	root = t.TempDir()
	src := t.TempDir()
	live := filepath.Join(root, "web", liveStaticCommit)
	if err := os.MkdirAll(live, 0o750); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{filepath.Join(live, "index.html"): "live", filepath.Join(src, "index.html"): "new"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web", Domains: []string{"www.example.com"}, RootDir: live}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://git.example.com/web.git", Branch: "main", BuildType: spec.BuildStatic}); err != nil {
		t.Fatal(err)
	}
	rt.staticRootDir = root
	rt.fetch = newFakeFetchWithCommits(src, sha).fetch
	rt.builder = deploy.New(nil, db, deploy.WithStaticSiteStore(db), deploy.WithStaticRootDir(root))
	return rt, db, root, sha
}

func startStaticCandidate(t *testing.T, rt *Router, db *store.DB) store.DeployCandidate {
	t.Helper()
	if rec, st := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{}`); rec.Code != http.StatusAccepted || !st.Static {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	c := waitCandidateBuild(t, rt, db)
	if c.Status != store.DeployCandidateRunning || c.StaticDir == "" {
		t.Fatalf("candidate = %+v", c)
	}
	return c
}

func liveRoot(t *testing.T, db *store.DB) string {
	t.Helper()
	site, err := db.GetStaticSite(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if len(site.Domains) != 1 || site.Domains[0] != "www.example.com" {
		t.Fatalf("the site lost its domains: %v", site.Domains)
	}
	return site.RootDir
}

func TestStaticCandidateStaysPrivateAndGoesLiveUnchanged(t *testing.T) {
	ctx := context.Background()
	rt, db, root, sha := newStaticCandidateRouter(t)
	before := liveRoot(t, db)
	c := startStaticCandidate(t, rt, db)
	if liveRoot(t, db) != before || !strings.HasPrefix(c.StaticDir, filepath.Join(root, c.ServiceName)) {
		t.Fatalf("the trial at %s changed the live site", c.StaticDir)
	}
	if gate, ok, err := db.LoginGateForDomain(ctx, c.Host); err != nil || !ok || !gate.Enabled {
		t.Fatalf("the private address is not behind the sign-in: %+v %v %v", gate, ok, err)
	}
	if sites, _ := db.ListStaticSites(ctx); len(sites) != 1 {
		t.Fatalf("the trial shows up as a site: %+v", sites)
	}

	if rec, _ := candidateCall(t, rt.handlePromoteDeployCandidate, http.MethodPost, ``); rec.Code != http.StatusOK {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if got := liveRoot(t, db); got != filepath.Join(root, "web", sha) {
		t.Fatalf("live root = %s", got)
	}
	attempts, err := db.ListDeployAttempts(ctx, "web")
	if err != nil || len(attempts) != 1 || attempts[0].ImageDigest != c.StaticDigest || attempts[0].Status != store.DeployAttemptStatusSucceeded {
		t.Fatalf("history = %+v, %v", attempts, err)
	}
	if _, err := os.Stat(filepath.Join(root, c.ServiceName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the trial files were left behind: %v", err)
	}
	if _, err := db.GetDeployCandidate(ctx, "web"); !errors.Is(err, store.ErrDeployCandidateNotFound) {
		t.Fatalf("the row outlived its promotion: %v", err)
	}
}

func TestStaticCandidateRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("an image", func(t *testing.T) {
		rt, _, _, _ := newStaticCandidateRouter(t)
		if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("start = %d %s", rec.Code, rec.Body)
		}
	})
	for name, change := range map[string]func(*testing.T, *Router, *store.DB, store.DeployCandidate){
		"protected since the start": func(t *testing.T, _ *Router, db *store.DB, _ store.DeployCandidate) {
			t.Helper()
			at := time.Now().UTC().Format(time.RFC3339)
			if err := errors.Join(
				db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: at}),
				db.SaveEnvironment(ctx, store.Environment{ID: "env", ProjectID: "p1", Name: "env", Protected: true, CreatedAt: at}),
				db.SetServiceEnvironment(ctx, "web", "env"),
			); err != nil {
				t.Fatal(err)
			}
		},
		"frozen since the start": func(t *testing.T, _ *Router, db *store.DB, _ store.DeployCandidate) {
			t.Helper()
			if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("web"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: time.Hour, Timezone: "UTC", Reason: "test"}}); err != nil {
				t.Fatal(err)
			}
		},
		"signed commits required since the start": func(t *testing.T, _ *Router, db *store.DB, _ store.DeployCandidate) {
			t.Helper()
			if err := db.SaveCommitSigning(ctx, store.CommitSigning{AppName: "web", Required: true}); err != nil {
				t.Fatal(err)
			}
		},
		"another version went live": func(t *testing.T, _ *Router, db *store.DB, _ store.DeployCandidate) {
			t.Helper()
			if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web", Domains: []string{"www.example.com"}, RootDir: t.TempDir()}); err != nil {
				t.Fatal(err)
			}
		},
		"files changed": func(t *testing.T, _ *Router, _ *store.DB, c store.DeployCandidate) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(c.StaticDir, "index.html"), []byte("tampered"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, _, _ := newStaticCandidateRouter(t)
			c := startStaticCandidate(t, rt, db)
			change(t, rt, db, c)
			before := liveRoot(t, db)
			want := http.StatusConflict
			// A freeze refusal answers 423 on every deploy path.
			if name == "frozen since the start" {
				want = http.StatusLocked
			}
			if rec, _ := candidateCall(t, rt.handlePromoteDeployCandidate, http.MethodPost, ``); rec.Code != want {
				t.Fatalf("promote = %d %s, want %d", rec.Code, rec.Body, want)
			}
			if after := liveRoot(t, db); after != before {
				t.Fatalf("a refused promote moved the site to %s", after)
			}
		})
	}
}

func TestStaticCandidateFilesGoWithTheTrial(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(*testing.T, *Router, store.DeployCandidate){
		"discarded": func(t *testing.T, rt *Router, _ store.DeployCandidate) {
			t.Helper()
			if rec, _ := candidateCall(t, rt.handleDiscardDeployCandidate, http.MethodDelete, ``); rec.Code != http.StatusOK {
				t.Fatalf("discard = %d %s", rec.Code, rec.Body)
			}
		},
		"expired": func(t *testing.T, rt *Router, c store.DeployCandidate) {
			t.Helper()
			for range 2 {
				if err := rt.SweepDeployCandidates(ctx, c.ExpiresAt); err != nil {
					t.Fatal(err)
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db, root, _ := newStaticCandidateRouter(t)
			c := startStaticCandidate(t, rt, db)
			end(t, rt, c)
			if _, err := os.Stat(filepath.Join(root, c.ServiceName)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("trial files left behind: %v", err)
			}
			if _, err := os.Stat(liveRoot(t, db)); err != nil {
				t.Fatalf("the live files are gone: %v", err)
			}
			if _, ok, _ := db.LoginGateForDomain(ctx, c.Host); ok {
				t.Fatal("the address is still known")
			}
		})
	}
}

func newCandidateServicesFixture(t *testing.T) canaryServicesFixture {
	t.Helper()
	f := newCanaryServicesFixture(t)
	f.rt.gateSecret = "test-gate" //nolint:gosec // not a credential
	ctx := context.Background()
	s, err := f.db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.PrimaryDomain, s.AppsBaseDomain = "panel.example.com", "apps.example.com"
	if err := f.db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCandidateOfOneServiceLeavesItsSiblingsAlone(t *testing.T) {
	ctx := context.Background()
	f := newCandidateServicesFixture(t)
	call := func(method, app, suffix, body string) (*httptest.ResponseRecorder, deployCandidateState) {
		rec := serve(f.rt, authedRequest(t, f.cookie, method, "/api/v1/apps/"+app+"/candidate"+suffix, body))
		var out deployCandidateState
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}
	if rec, st := call(http.MethodPost, "shop-api", "", `{"ref":"next"}`); rec.Code != http.StatusAccepted || !st.CanBuild {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	req := <-f.built
	if req.ServiceName != "shop-api" || req.Service.Build.BaseDirectory != "api" {
		t.Fatalf("built %s from %q, want only the api service", req.ServiceName, req.Service.Build.BaseDirectory)
	}
	var c store.DeployCandidate
	for deadline := time.Now().Add(10 * time.Second); c.Status != store.DeployCandidateRunning; time.Sleep(10 * time.Millisecond) {
		var err error
		if c, err = f.db.GetDeployCandidate(ctx, "shop-api"); err != nil || c.Status == store.DeployCandidateFailed || time.Now().After(deadline) {
			t.Fatalf("candidate = %+v, %v", c, err)
		}
	}
	if c.Image != "shop-api:"+f.sha || len(f.built) > 0 {
		t.Fatalf("candidate image = %s, more builds: %d", c.Image, len(f.built))
	}

	// The name of the group has no service of its own, but shows what can be tried.
	rec, group := call(http.MethodGet, "shop", "", "")
	got := map[string]candidateServiceResource{}
	for _, s := range group.Services {
		got[s.Service] = s
	}
	if rec.Code != http.StatusOK || len(got) != 3 || !got["api"].Active || got["web"].Active || !got["web"].FromGit || got["cache"].FromGit {
		t.Fatalf("group = %d %s", rec.Code, rec.Body)
	}
	if rec, _ := call(http.MethodPost, "shop-cache", "", `{"ref":"main"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("building a ready made image = %d %s", rec.Code, rec.Body)
	}
}

func TestCandidateNeedsAccessToTheAppThatHoldsTheRepository(t *testing.T) {
	const plain = "candidate-services-token" //nolint:gosec // fake fixture, not a real credential
	f := newCandidateServicesFixture(t)
	if err := f.db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_candidate", Name: "ci", TokenHash: hashToken(plain), Abilities: []string{AbilityRead, AbilityDeploy}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	attachDoc(t, f.db, stmtDoc("Deny", `"deploy"`, `"app:shop-web"`), store.PrincipalTypeToken, "tok_candidate")
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/apps/shop-api/candidate", `{"ref":"main"}`, plain))
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "shop-web") || len(f.built) > 0 {
		t.Fatalf("start = %d %s, built %d", rec.Code, rec.Body, len(f.built))
	}
	if _, err := f.db.GetDeployCandidate(context.Background(), "shop-api"); !errors.Is(err, store.ErrDeployCandidateNotFound) {
		t.Fatalf("a refused trial was recorded: %v", err)
	}
}
