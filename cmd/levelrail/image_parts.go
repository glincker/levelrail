package main

import (
	"context"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// imageParts keeps the parts of multi-platform images in the store.
type imageParts struct{ db *store.DB }

func (s imageParts) SaveImageParts(ctx context.Context, p build.ImageParts) error {
	// ref: 1bdaf777cf4a
	return s.db.SaveImageParts(ctx, store.ImageParts{
		Tag: p.Tag, AppName: p.App, Ref: p.Ref, Digest: p.Digest, MainPlatform: p.MainPlatform, Parts: p.Parts,
	})
}

func (s imageParts) ImageParts(ctx context.Context, tag string) (build.ImageParts, bool, error) {
	p, found, err := s.db.GetImageParts(ctx, tag)
	return build.ImageParts{
		Tag: p.Tag, App: p.AppName, Ref: p.Ref, Digest: p.Digest, MainPlatform: p.MainPlatform, Parts: p.Parts,
	}, found, err
}

func (s imageParts) DeleteImageParts(ctx context.Context, tag string) error {
	return s.db.DeleteImageParts(ctx, tag)
}

// nodeImageVariant picks the part of a multi-platform image that fits a node's CPU type.
func nodeImageVariant(db *store.DB, client *docker.Client) func(ctx context.Context, nodeID, ref string) (string, error) {
	parts := build.PartDelivery{Parts: imageParts{db: db}, ImageID: client.InspectImageID, Config: sharedTransferConfig}
	return func(ctx context.Context, nodeID, ref string) (string, error) {
		n, err := db.GetNode(ctx, nodeID)
		if err != nil {
			return "", err
		}
		if n.AgentOS == "" || n.AgentArch == "" {
			return "", nil
		}
		return parts.Variant(ctx, ref, build.ContainerPlatform(n.AgentOS+"/"+n.AgentArch))
	}
}
