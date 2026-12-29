package docker

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"

	dockerclient "github.com/moby/moby/client"
)

// ImageRecord is one local image as the Engine API reports it.
type ImageRecord struct {
	ID          string
	Tags        []string
	RepoDigests []string
	SizeBytes   int64
	SharedBytes int64
	Containers  int64
	CreatedAt   time.Time
	Labels      map[string]string
	// Instance is the control plane this listing is for, see Owned.
	Instance string
}

// MatchesRef reports whether any ref names this image by id, tag or digest.
func (r ImageRecord) MatchesRef(refs []string) bool {
	for _, ref := range refs {
		if ref == "" {
			continue
		}
		if ref == r.ID || slices.Contains(r.Tags, ref) || slices.Contains(r.RepoDigests, ref) {
			return true
		}
		// A ref may spell the registry or carry a tag, so the digest alone decides.
		if _, digest, ok := strings.Cut(ref, "@"); ok {
			if digest == r.ID || slices.ContainsFunc(r.RepoDigests, func(d string) bool { return strings.HasSuffix(d, "@"+digest) }) {
				return true
			}
		}
	}
	return false
}

// PruneDanglingImagesKeeping removes our own dangling images one by one,
// skipping protected ones and every image this instance did not build.
func (c *Client) PruneDanglingImagesKeeping(ctx context.Context, protected []string) (PruneImagesResult, error) {
	return c.pruneDanglingImages(ctx, protected, nil)
}

func (c *Client) pruneDanglingImages(ctx context.Context, protected []string, kept func(ImageRecord) bool) (PruneImagesResult, error) {
	recs, err := c.ListAllImages(ctx)
	if err != nil {
		return PruneImagesResult{}, err
	}
	var res PruneImagesResult
	for _, r := range prunableImages(recs, protected, kept) {
		// Non-forced, so the daemon keeps any image still in use.
		if err := c.RemoveImage(ctx, r.ID); err != nil {
			continue
		}
		res.Removed = append(res.Removed, r.ID)
		res.ReclaimedBytes += uint64(freedImageBytes(r)) //nolint:gosec // guarded non-negative
	}
	return res, nil
}

// prunableImages is the one selection both the plan and the real run use.
func prunableImages(recs []ImageRecord, protected []string, kept func(ImageRecord) bool) []ImageRecord {
	var out []ImageRecord
	for _, r := range recs {
		if len(r.Tags) != 0 || r.Containers > 0 || !r.Owned() || r.MatchesRef(protected) || (kept != nil && kept(r)) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func freedImageBytes(r ImageRecord) int64 { return max(r.SizeBytes-max(r.SharedBytes, 0), 0) }

// ImageLayer is one history entry of an image, newest layer first.
type ImageLayer struct {
	ID        string
	CreatedBy string
	SizeBytes int64
	CreatedAt time.Time
}

// ImageInventory lists and manages every image on a node.
type ImageInventory interface {
	ListAllImages(ctx context.Context) ([]ImageRecord, error)
	ImageLayerHistory(ctx context.Context, ref string) ([]ImageLayer, error)
	RemoveImage(ctx context.Context, id string) error
}

// ListAllImages returns every local image with its size, digests and the
// number of containers using it, newest first.
func (c *Client) ListAllImages(ctx context.Context) ([]ImageRecord, error) {
	summaries, err := c.cli.ImageList(ctx, dockerclient.ImageListOptions{SharedSize: true})
	if err != nil {
		return nil, fmt.Errorf("docker: list all images: %w", err)
	}
	instance := ImageInstance(ctx)
	if instance == "" {
		instance = c.instanceLabelValue
	}
	out := make([]ImageRecord, 0, len(summaries.Items))
	for _, s := range summaries.Items {
		out = append(out, ImageRecord{
			ID: s.ID, Tags: s.RepoTags, RepoDigests: s.RepoDigests,
			SizeBytes: s.Size, SharedBytes: s.SharedSize, Containers: s.Containers,
			CreatedAt: time.Unix(s.Created, 0).UTC(), Labels: s.Labels, Instance: instance,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// ImageLayerHistory returns the layers of ref, newest first. A missing
// image returns nil.
func (c *Client) ImageLayerHistory(ctx context.Context, ref string) ([]ImageLayer, error) {
	items, err := c.cli.ImageHistory(ctx, ref)
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("docker: image history %q: %w", ref, err)
	}
	out := make([]ImageLayer, 0, len(items.Items))
	for _, it := range items.Items {
		out = append(out, ImageLayer{ID: it.ID, CreatedBy: it.CreatedBy, SizeBytes: it.Size, CreatedAt: time.Unix(it.Created, 0).UTC()})
	}
	return out, nil
}

// RemoveImage deletes an image by ID without force, so Docker refuses when a
// container still uses it. A missing image is not an error.
func (c *Client) RemoveImage(ctx context.Context, id string) error {
	_, err := c.cli.ImageRemove(ctx, id, dockerclient.ImageRemoveOptions{Force: false, PruneChildren: false})
	if err != nil && !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("docker: remove image %q: %w", id, err)
	}
	return nil
}
