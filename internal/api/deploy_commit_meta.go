package api

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/webhook"
)

type commitMeta struct {
	Branch  string
	Message string
	Author  string
}

type commitMetaKey struct{}

// withPushCommitMeta carries a push's commit metadata to the deploy
// attempt row minted deeper in the call chain.
func withPushCommitMeta(ctx context.Context, ev webhook.PushEvent) context.Context {
	branch, _ := strings.CutPrefix(ev.Ref, "refs/heads/")
	if strings.HasPrefix(branch, "refs/") {
		branch = ""
	}
	return context.WithValue(ctx, commitMetaKey{}, commitMeta{
		Branch:  branch,
		Message: ev.HeadMessage,
		Author:  ev.HeadAuthor,
	})
}

// commitRef is a full or short commit hash, which names no branch.
var commitRef = lazyre.New(`^[0-9a-f]{7,64}$`)

// withRefBranch records the branch a deploy was asked to build, unless the caller
// already described the commit. A bare name is taken as a branch, as the git source does.
func withRefBranch(ctx context.Context, ref string) context.Context {
	if _, known := ctx.Value(commitMetaKey{}).(commitMeta); known {
		return ctx
	}
	branch := strings.TrimPrefix(ref, "refs/heads/")
	if branch == "" || strings.HasPrefix(branch, "refs/") || commitRef.MatchString(branch) {
		return ctx
	}
	return context.WithValue(ctx, commitMetaKey{}, commitMeta{Branch: branch})
}

func commitMetaFrom(ctx context.Context) commitMeta {
	m, _ := ctx.Value(commitMetaKey{}).(commitMeta)
	return m
}

func withUploadCommitMeta(ctx context.Context, m sourceupload.Meta) context.Context {
	return context.WithValue(ctx, commitMetaKey{}, commitMeta{Message: uploadMessage(m)})
}
