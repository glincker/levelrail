package deploy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
)

// ErrCandidateTreeChanged means the files of a static candidate are gone or are not the ones that were tried.
var ErrCandidateTreeChanged = errors.New("deploy: the files that were tried are gone or changed")

// BuildStaticCandidate runs req through the normal static deploy path into root/<req.CandidateTree> and
// stops at the point where the live site would change. It returns the directory with the built files.
func BuildStaticCandidate(ctx context.Context, b CandidateBuilder, req Request, root string, progress func(build.ProgressEvent)) (dir string, stats StaticTreeStats, err error) {
	// ref: 5fc4b0ceb87f
	if root == "" || req.CandidateTree == "" || req.CandidateTree == req.ServiceName || req.Service.Build.Type != spec.BuildStatic {
		return "", stats, errors.New("deploy: a static candidate needs a static build and a directory of its own")
	}
	rel, err := staticDestRel(req.CandidateTree, req.CommitSHA)
	if err != nil {
		return "", stats, err
	}
	req.Candidate = true
	req.Commit = func() error { return errCandidateBuilt }
	_, err = b.Deploy(ctx, req, progress)
	if err == nil {
		return "", stats, errors.New("deploy: candidate build did not stop before the site changed")
	}
	if !errors.Is(err, errCandidateBuilt) {
		return "", stats, err
	}
	dir = filepath.Join(root, rel)
	if stats, err = HashStaticTree(dir); err != nil {
		return "", stats, err
	}
	if stats.Files == 0 {
		return "", stats, errors.New("deploy: the build produced no files")
	}
	return dir, stats, nil
}

// PublishCandidateTree copies the tried files at dir to root/<service>/<commit>, where the site's own
// releases live, and returns that directory. The copy must hash to digest before it replaces anything.
func PublishCandidateTree(root, dir, service, commit, digest string) (string, error) {
	if root == "" || commit == "" || digest == "" {
		return "", errors.New("deploy: publish candidate: static root, commit and digest are required")
	}
	destRel, err := staticDestRel(service, commit)
	if err != nil {
		return "", err
	}
	srcRel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(srcRel) || srcRel == "." || srcRel == destRel {
		return "", fmt.Errorf("deploy: publish candidate: %q is not a trial directory of the static root", dir)
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return "", ErrCandidateTreeChanged
	}
	rules, err := spec.LoadStaticSidecar(dir)
	if err != nil {
		return "", fmt.Errorf("deploy: publish candidate: %w", err)
	}
	staticRoot, err := os.OpenRoot(root)
	if err != nil {
		return "", fmt.Errorf("deploy: open static root: %w", err)
	}
	defer staticRoot.Close() //nolint:errcheck // handle only used for confined copies
	var token [8]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", fmt.Errorf("deploy: publish candidate: %w", err)
	}
	stagingRel := filepath.Join(staticStagingDir, hex.EncodeToString(token[:]))
	staging := filepath.Join(root, stagingRel)
	defer os.RemoveAll(staging) //nolint:errcheck // gone already after a successful swap
	if err := copyStaticDir(staticRoot, srcRel, staticRoot, stagingRel); err != nil {
		return "", fmt.Errorf("deploy: publish candidate: %w", err)
	}
	// The digest covers the site's own files; sidecars are remade after the swap.
	if err := removeGeneratedSidecars(staging, generatedSidecars(dir)); err != nil {
		return "", fmt.Errorf("deploy: publish candidate: %w", err)
	}
	stats, err := HashStaticTree(staging)
	if err != nil {
		return "", err
	}
	if stats.Digest != digest {
		return "", ErrCandidateTreeChanged
	}
	dest := filepath.Join(root, destRel)
	if err := swapIntoPlace(staging, dest); err != nil {
		return "", fmt.Errorf("deploy: publish candidate: %w", err)
	}
	precompressStaticTree(context.Background(), dest, slog.Default())
	if rules == nil {
		// Rules of an earlier build of this commit must not apply to these files.
		if err := os.Remove(spec.StaticSidecarPath(dest)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("deploy: publish candidate: %w", err)
		}
		return dest, nil
	}
	if err := spec.WriteStaticSidecar(dest, rules); err != nil {
		return "", fmt.Errorf("deploy: publish candidate: %w", err)
	}
	return dest, nil
}
