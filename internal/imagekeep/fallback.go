package imagekeep

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Records lists the kept copies.
type Records interface {
	ListKeptImages(ctx context.Context) ([]store.KeptImage, error)
}

// Login returns the login for a kept copy; credentialID "" means the built-in registry.
type Login func(ctx context.Context, credentialID, ref string) (*docker.RegistryAuth, error)

// Copy is a kept copy that can stand in for a source image.
type Copy struct {
	ID     string
	Ref    string
	Digest string
	Auth   *docker.RegistryAuth
}

// Match finds the kept copy of exactly this image and source digest, with its login.
// ok is false when there is none; a different digest of the same image never matches.
func Match(ctx context.Context, records Records, login Login, image, digest string) (Copy, bool, error) {
	// ref: a89f4fe76643
	repo := Repo(image)
	if digest == "" {
		digest = docker.ImageDigestOf(image)
	}
	if repo == "" || digest == "" {
		return Copy{}, false, nil
	}
	rows, err := records.ListKeptImages(ctx)
	if err != nil {
		return Copy{}, false, fmt.Errorf("imagekeep: list kept images: %w", err)
	}
	for _, k := range rows {
		if k.SourceRepo != repo || k.SourceDigest != digest {
			continue
		}
		auth, err := login(ctx, k.CredentialID, k.CopyRef)
		if err != nil {
			return Copy{}, false, fmt.Errorf("imagekeep: login for kept copy %s: %w", k.ID, err)
		}
		return Copy{ID: k.ID, Ref: k.CopyRef, Digest: k.CopyDigest, Auth: auth}, true, nil
	}
	return Copy{}, false, nil
}
