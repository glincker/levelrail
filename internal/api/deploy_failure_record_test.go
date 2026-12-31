package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestTriggerGitDeploy_DeadRemoteRecordsOneRedactedAttempt(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, nil)
	rt.builder = &fakeBuilder{tag: "web:sha"}
	rt.gitSourceSecrets = newFakeGitSourceSecrets()
	repo := credentialURL("user", "git.example.com/org/web.git")
	rt.resolveBranchSHA = func(context.Context, string, string, string) (string, error) {
		return "", errors.New("dial " + repo + ": no route to host")
	}
	if err := db.SaveGitSource(t.Context(), store.GitSource{ServiceName: "web", RepoURL: repo, Branch: "main", BuildType: "railpack"}); err != nil {
		t.Fatal(err)
	}
	_, err := rt.triggerGitDeploy(t.Context(), "web", "main", store.DeployAttemptSourceSchedule)
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v, want redacted failure", err)
	}
	attempts, err := db.ListDeployAttempts(t.Context(), "web")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v, %v, want 1", attempts, err)
	}
	a := attempts[0]
	if a.Status != store.DeployAttemptStatusFailed || !strings.Contains(a.Error, "no route to host") || strings.Contains(a.Error, "hunter2") {
		t.Fatalf("attempt = %+v", a)
	}
}

func TestDeployFromGitSource_InvalidBuildSettingsRecordsAttempt(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, nil)
	rt.builder = &fakeBuilder{tag: "web:sha"}
	rt.gitSourceSecrets = newFakeGitSourceSecrets()
	rt.gitSourceFetch = func(context.Context, string, string, string) (string, func(), error) {
		return t.TempDir(), func() {}, nil
	}
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile", BaseDirectory: "a", BuildPath: "b/Dockerfile"}
	if err := db.SaveGitSource(t.Context(), gs); err != nil {
		t.Fatal(err)
	}
	status, msg := rt.deployFromGitSource(t.Context(), "web", gs, "main", "main", nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d %s", status, msg)
	}
	attempts, err := db.ListDeployAttempts(t.Context(), "web")
	if err != nil || len(attempts) != 1 || attempts[0].Status != store.DeployAttemptStatusFailed {
		t.Fatalf("attempts = %+v, %v", attempts, err)
	}
}

func TestGitDeployError(t *testing.T) {
	for status, want := range map[int]bool{
		http.StatusOK: false, http.StatusAccepted: false, http.StatusMultiStatus: true, http.StatusConflict: true,
	} {
		if got := gitDeployError(status, "x") != nil; got != want {
			t.Errorf("gitDeployError(%d) failed = %v, want %v", status, got, want)
		}
	}
}
