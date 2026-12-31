package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSyncApplyRequestMasksRepoCredentials(t *testing.T) {
	rec := store.StackSyncRecord{}
	rec.Config.RepoURL = "https://bot:s3cret@example.com/org/stack.git"

	got := syncApplyRequest(rec, nil, "abc123").GitRepo

	if strings.Contains(got, "s3cret") || got == "" {
		t.Fatalf("GitRepo = %q, want the URL without its password", got)
	}
}
