package imagekeep

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

// Engine is what a copy needs from the Docker engine on this server.
type Engine interface {
	docker.ImagePuller
	docker.ImagePinner
	docker.ImagePusher
	ListAllImages(ctx context.Context) ([]docker.ImageRecord, error)
	InspectImageDetails(ctx context.Context, ref string) (*docker.ImageDetails, error)
}

// ErrNoSource means the image is neither on this server nor readable from its registry.
var ErrNoSource = errors.New("the image is not on this server and could not be pulled from its registry")

// ErrNotVerified means the destination did not return the digest that was pushed.
var ErrNotVerified = errors.New("the destination registry did not return the pushed digest, so the copy is not recorded")

const untagTimeout = time.Minute

// Job is one copy of repo@digest to DestRepo.
type Job struct {
	SourceRepo   string
	SourceDigest string
	SourceAuth   *docker.RegistryAuth
	DestRepo     string
	DestAuth     *docker.RegistryAuth
	// Admit may refuse the copy once its size is known, before anything is uploaded.
	Admit func(sizeBytes int64) error
}

// Result is a verified copy.
type Result struct {
	Ref       string
	Digest    string
	SizeBytes int64
	// ConfigDigest is "" when the engine does not report it, never a digest of another kind.
	ConfigDigest string
	// Platform is os/arch, with the variant where the image names one.
	Platform string
}

// Local finds the image on this server that carries repo@digest.
func Local(ctx context.Context, records []docker.ImageRecord, repo, digest string) (docker.ImageRecord, bool) {
	// ref: eee206cf536d
	names := LocalRepos(ctx, repo)
	for _, r := range records {
		if slices.ContainsFunc(r.RepoDigests, func(d string) bool {
			name, got, ok := strings.Cut(d, "@")
			return ok && got == digest && slices.Contains(names, Repo(name))
		}) {
			return r, true
		}
	}
	return docker.ImageRecord{}, false
}

// Run tags, pushes and reads the copy back. readBack asks the destination for a digest.
func Run(ctx context.Context, e Engine, readBack func(ctx context.Context, ref, digest string) (string, error), j Job) (Result, error) {
	source := j.SourceRepo + "@" + j.SourceDigest
	rec, err := find(ctx, e, j)
	if err != nil {
		return Result{}, err
	}
	if rec.ID == "" {
		if err := e.PullImage(ctx, source, j.SourceAuth); err != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrNoSource, err)
		}
		if rec, err = find(ctx, e, j); err != nil {
			return Result{}, err
		}
		if rec.ID == "" {
			return Result{}, ErrNoSource
		}
	}
	if j.Admit != nil {
		if err := j.Admit(rec.SizeBytes); err != nil {
			return Result{}, err
		}
	}
	details, err := e.InspectImageDetails(ctx, rec.ID)
	if err != nil {
		return Result{}, fmt.Errorf("imagekeep: inspect image: %w", err)
	}
	tagged := j.DestRepo + ":" + CopyTag(j.SourceDigest)
	if err := e.TagImage(ctx, rec.ID, tagged); err != nil {
		return Result{}, fmt.Errorf("imagekeep: tag copy: %w", err)
	}
	// The helper tag goes even when the caller gave up, so it never holds the image.
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), untagTimeout)
		defer cancel()
		_ = e.UntagImage(cctx, tagged)
	}()
	digest, err := e.PushImage(ctx, tagged, j.DestAuth)
	if err != nil {
		return Result{}, fmt.Errorf("imagekeep: push copy: %w", err)
	}
	got, err := readBack(ctx, j.DestRepo, digest)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %w", ErrNotVerified, err)
	}
	if got != digest {
		return Result{}, ErrNotVerified
	}
	platform := details.OS + "/" + details.Arch
	if details.Variant != "" {
		platform += "/" + details.Variant
	}
	return Result{
		Ref: j.DestRepo + "@" + digest, Digest: digest, SizeBytes: rec.SizeBytes,
		ConfigDigest: details.ConfigDigest, Platform: platform,
	}, nil
}

func find(ctx context.Context, e Engine, j Job) (docker.ImageRecord, error) {
	records, err := e.ListAllImages(ctx)
	if err != nil {
		return docker.ImageRecord{}, fmt.Errorf("imagekeep: list images: %w", err)
	}
	rec, _ := Local(ctx, records, j.SourceRepo, j.SourceDigest)
	return rec, nil
}
