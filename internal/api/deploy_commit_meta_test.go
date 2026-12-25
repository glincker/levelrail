package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/webhook"
)

func TestWithRefBranch(t *testing.T) {
	t.Parallel()
	for ref, want := range map[string]string{
		"master": "master", "refs/heads/feat/x": "feat/x", "": "", "refs/tags/v1": "",
		"abc1234": "", "0123456789abcdef0123456789abcdef01234567": "",
	} {
		if got := commitMetaFrom(withRefBranch(context.Background(), ref)).Branch; got != want {
			t.Errorf("withRefBranch(%q) branch = %q, want %q", ref, got, want)
		}
	}
	tagPush := withPushCommitMeta(context.Background(), webhook.PushEvent{Ref: "refs/tags/v1", HeadMessage: "release"})
	if got := commitMetaFrom(withRefBranch(tagPush, "main")); got.Branch != "" || got.Message != "release" {
		t.Errorf("a described push was changed: %+v", got)
	}
}
