package api

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
)

// externalImageUpdate says whether the registry tag moved past the image a container runs.
type externalImageUpdate struct {
	// Available is null when it could not be told.
	Available    *bool  `json:"available"`
	LatestDigest string `json:"latest_digest,omitempty"`
	CheckedAt    string `json:"checked_at"`
}

type externalDigestKey struct {
	router *Router
	image  string
}

type externalDigestEntry struct {
	digest string
	at     time.Time
}

// externalDigests keeps page views from turning into registry traffic.
var externalDigests sync.Map

// latestExternalDigest returns the tag's digest, empty when the registry did not say.
func (rt *Router) latestExternalDigest(ctx context.Context, image string) externalDigestEntry {
	// ref: 02d9b15173a5
	key := externalDigestKey{rt, image}
	if v, ok := externalDigests.Load(key); ok {
		if e, ok := v.(externalDigestEntry); ok && time.Since(e.at) < imageupdate.IntervalFromEnv(rt.logger) {
			return e
		}
	}
	lctx, cancel := rt.imageCheckContext(ctx)
	defer cancel()
	digest, err := rt.manifestCheckerFor(lctx, image).ManifestDigest(lctx, image, nil)
	e := externalDigestEntry{digest: digest, at: time.Now()}
	if err != nil {
		e.digest = ""
		rt.logger.Debug("api: external app update check failed", slog.String("image", image), slog.String("error", err.Error()))
	}
	// A request the client gave up on says nothing about the registry.
	if ctx.Err() == nil {
		externalDigests.Store(key, e)
	}
	return e
}

// runsDigest reports whether the local image is latest; nil when it has no digest from that repository.
func runsDigest(image string, repoDigests []string, latest string) *bool {
	var behind *bool
	for _, rd := range repoDigests {
		named, err := reference.ParseNormalizedNamed(rd)
		if err != nil || !sameImageRepo(named.Name(), image) {
			continue
		}
		canonical, ok := named.(reference.Canonical)
		if !ok {
			continue
		}
		available := canonical.Digest().String() != latest
		if !available {
			return &available
		}
		behind = &available
	}
	return behind
}

// addExternalUpdates fills Update for each present container that runs a tagged image. It only reads.
func (rt *Router) addExternalUpdates(ctx context.Context, runtime docker.Runtime, all []docker.ContainerState, containers []externalAppContainer) {
	inventory, ok := runtime.(docker.ImageInventory)
	if !ok || rt.imageManifests == nil {
		return
	}
	images, err := inventory.ListAllImages(ctx)
	if err != nil {
		rt.logger.Warn("api: external apps: list images failed", slog.String("error", err.Error()))
		return
	}
	digests := map[string][]string{}
	for _, img := range images {
		digests[img.ID] = img.RepoDigests
	}
	imageIDs := map[string]string{}
	for _, c := range all {
		imageIDs[c.Name] = c.ImageID
	}
	for i := range containers {
		c := &containers[i]
		// A pinned or bare image ID has no tag that can move.
		if c.State == externalMissing || strings.Contains(c.Image, "@") || strings.HasPrefix(c.Image, "sha256:") {
			continue
		}
		latest := rt.latestExternalDigest(ctx, c.Image)
		update := &externalImageUpdate{LatestDigest: latest.digest, CheckedAt: latest.at.UTC().Format(time.RFC3339)}
		if latest.digest != "" {
			update.Available = runsDigest(c.Image, digests[imageIDs[c.Name]], latest.digest)
		}
		c.Update = update
	}
}
