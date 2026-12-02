package sourcecache

import (
	"context"
	"fmt"
	"io"

	"github.com/go-git/go-git/v5/plumbing"
)

// CommitObject returns the raw commit object of ref (headers, signature and message),
// fetching it into the mirror first when it is not cached.
func (c *Cache) CommitObject(ctx context.Context, repoURL, ref, token string) ([]byte, error) {
	mirrorDir, release, err := c.acquire(repoURL, scopeOf(ctx))
	if err != nil {
		return nil, err
	}
	defer release()
	repo, err := c.openMirror(mirrorDir)
	if err != nil {
		return nil, err
	}
	hash, ok := resolve(repo, ref)
	if !ok || !isFullHash(ref) {
		if IsOffline(ctx) {
			return nil, fmt.Errorf("%w: %s", ErrNotCached, shortRef(ref))
		}
		if err := c.refresh(ctx, repoURL, token, mirrorDir, repo); err != nil {
			return nil, err
		}
		if repo, err = c.openMirror(mirrorDir); err != nil {
			return nil, err
		}
		if hash, ok = resolve(repo, ref); !ok {
			return nil, fmt.Errorf("%w: %s", ErrCommitNotFound, shortRef(ref))
		}
	}
	obj, err := repo.Storer.EncodedObject(plumbing.CommitObject, hash)
	if err != nil {
		return nil, fmt.Errorf("sourcecache: read commit %s: %w", shortRef(ref), err)
	}
	r, err := obj.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(r)
}
