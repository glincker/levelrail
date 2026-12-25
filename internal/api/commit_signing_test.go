package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/commitsig"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

// signedCommit builds a real commit in a temp repo signed with ssh-keygen and
// returns the raw commit object and the public key line.
func signedCommit(t *testing.T, dir, keyName string, sign bool) ([]byte, string) {
	t.Helper()
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen not installed")
	}
	key := filepath.Join(dir, keyName)
	run := func(name string, args ...string) []byte {
		cmd := exec.Command(name, args...) //nolint:gosec // fixed test tools
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v: %s", name, args, err, out)
		}
		return out
	}
	run("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key)
	pub, err := os.ReadFile(key + ".pub") //nolint:gosec // temp test dir
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		run("git", "init", "-q")
	}
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(keyName), 0o600); err != nil {
		t.Fatal(err)
	}
	run("git", "add", "f.txt")
	args := []string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "gpg.format=ssh", "-c", "user.signingkey=" + key}
	if sign {
		args = append(args, "commit", "-q", "-S", "-m", "signed")
	} else {
		args = append(args, "commit", "-q", "-m", "plain")
	}
	run("git", args...)
	return run("git", "cat-file", "commit", "HEAD"), strings.TrimSpace(string(pub))
}

func TestCommitSigningCodesWithRealSSHSignature(t *testing.T) {
	dir := t.TempDir()
	signed, pub := signedCommit(t, dir, "good", true)
	other, otherPub := signedCommit(t, t.TempDir(), "other", true)
	plain, _ := signedCommit(t, t.TempDir(), "p", false)

	cases := []struct {
		name string
		raw  []byte
		keys []string
		want string
	}{
		{"allowed", signed, []string{pub}, ""},
		{"unsigned", plain, []string{pub}, errCodeCommitUnsigned},
		{"unknown key", other, []string{pub}, errCodeCommitUnknownKey},
		{"other key allowed", other, []string{pub, otherPub}, ""},
	}
	for _, c := range cases {
		if got := commitSigningCode(commitsig.Check(c.raw, c.keys)); got != c.want {
			t.Errorf("%s: code %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCommitSigningPolicyRoundTrip(t *testing.T) {
	rt, db, _, cookie := newRotationRouter(t)
	_ = db
	_, pub := signedCommit(t, t.TempDir(), "k", false)
	path := "/api/v1/apps/web/commit-signing"
	if rec := rotationDo(t, rt, cookie, http.MethodPut, path, `{"required":true,"allowed_keys":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("require without keys = %d", rec.Code)
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPut, path, `{"required":true,"allowed_keys":["not a key"]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad key = %d", rec.Code)
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPut, path, `{"required":true,"allowed_keys":["`+pub+`"]}`); rec.Code != http.StatusOK {
		t.Fatalf("put = %d: %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetCommitSigning(context.Background(), "web")
	if err != nil || !got.Required || len(got.AllowedKeys) != 1 {
		t.Fatalf("stored %+v %v", got, err)
	}
	if rec := rotationDo(t, rt, cookie, http.MethodGet, path, ""); !strings.Contains(rec.Body.String(), `"required":true`) {
		t.Fatalf("get = %s", rec.Body.String())
	}
	if rec := rotationDo(t, rt, cookie, http.MethodPut, "/api/v1/apps/ghost/commit-signing", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing app = %d", rec.Code)
	}
}

func TestCheckoutSeamsRefuseUnallowedCommitsPerApp(t *testing.T) {
	repo := t.TempDir()
	_, goodPub := signedCommit(t, repo, "good", true)
	shaOut, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output() //nolint:gosec // test repo
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(shaOut))
	other := t.TempDir()
	_, otherPub := signedCommit(t, other, "other", true)

	db := openTestDB(t)
	seedApp(t, db, "web")
	cache := sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithSourceCache(cache))
	ctx := context.Background()
	policy := func(keys ...string) {
		t.Helper()
		if err := db.SaveCommitSigning(ctx, store.CommitSigning{AppName: "web", Required: true, AllowedKeys: keys}); err != nil {
			t.Fatal(err)
		}
	}
	appCtx := withCommitSigningApp(ctx, "web")

	// Class one: fetchFunc seam (manual builds, redeploys, rollbacks to a git release).
	policy(otherPub)
	_, _, _, err = rt.gitCheckout(appCtx, repo, sha, "")
	var ce *commitSigningError
	if !errors.As(err, &ce) || ce.code != errCodeCommitUnknownKey {
		t.Fatalf("manual checkout err = %v, want %s", err, errCodeCommitUnknownKey)
	}
	// Class two: gitSourceFetch seam (push, preview, branch deploy, compose and release deploys).
	if _, _, err := rt.gitCheckoutWithToken(appCtx, repo, sha, ""); !errors.As(err, &ce) || ce.code != errCodeCommitUnknownKey {
		t.Fatalf("source checkout err = %v", err)
	}
	// An allowed key and an app with no name in ctx both pass.
	policy(goodPub)
	if _, _, cleanup, err := rt.gitCheckout(appCtx, repo, sha, ""); err != nil {
		t.Fatalf("allowed commit refused: %v", err)
	} else {
		cleanup()
	}
	policy(otherPub)
	if _, _, cleanup, err := rt.gitCheckout(ctx, repo, sha, ""); err != nil {
		t.Fatalf("no app in ctx must not be gated: %v", err)
	} else {
		cleanup()
	}
}

// A compose app has no policy of its own, so a commit must satisfy every member's.
func TestCommitSigning_ComposeAppUsesMemberPolicies(t *testing.T) {
	repo := t.TempDir()
	_, goodPub := signedCommit(t, repo, "good", true)
	_, otherPub := signedCommit(t, t.TempDir(), "other", true)
	shaOut, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output() //nolint:gosec // test repo
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(string(shaOut))
	e := newPushEnv(t)
	ctx := context.Background()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/stack/compose", composeRepoFile))
	if rec.Code != http.StatusOK {
		t.Fatalf("seed stack = %d %s", rec.Code, rec.Body.String())
	}
	if err := e.db.SaveGitSource(ctx, store.GitSource{ServiceName: "stack", RepoURL: repo, Branch: "main", BuildType: "compose", ComposePath: "compose.yaml"}); err != nil {
		t.Fatal(err)
	}
	check := func(step, want string) {
		t.Helper()
		got := ""
		_, cleanup, err := e.rt.gitCheckoutWithToken(withCommitSigningApp(ctx, "stack"), repo, sha, "")
		var ce *commitSigningError
		if errors.As(err, &ce) {
			got = ce.code
		} else if err != nil {
			t.Fatalf("%s: checkout: %v", step, err)
		} else {
			cleanup()
		}
		if got != want {
			t.Fatalf("%s: checkout code = %q, want %q", step, got, want)
		}
		if code, msg := e.rt.commitSigningRefusal(ctx, "stack", sha); code != want {
			t.Fatalf("%s: push code = %q %q, want %q", step, code, msg, want)
		}
	}
	policy := func(app, key string) {
		t.Helper()
		if err := e.db.SaveCommitSigning(ctx, store.CommitSigning{AppName: app, Required: true, AllowedKeys: []string{key}}); err != nil {
			t.Fatal(err)
		}
	}
	check("no policy", "")
	policy("stack-web", goodPub)
	check("allowed by the only policy", "")
	policy("stack-worker", otherPub)
	check("refused by one member", errCodeCommitUnknownKey)
	if _, err := e.db.ExecContext(ctx, `UPDATE app_commit_signing SET allowed_keys = '{' WHERE app_name = 'stack-worker'`); err != nil {
		t.Fatal(err)
	}
	check("unreadable policy", errCodeCommitUnverifiable)
}
