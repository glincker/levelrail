package bundle

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/kit/semver"
)

// Names of the signed image id index a release publishes after its images.
const (
	ImagesIndexName    = "images.json"
	ImagesIndexSigName = "images.json.sigstore.json"
	imagesIndexSchema  = 1
	// ImagesIndexSince is the first release that publishes a signed images.json.
	ImagesIndexSince = "1.7.5"
)

// IndexRequired reports whether a signed bundle of this version must carry the
// signed index. An unreadable version counts as new, so a bad label never relaxes it.
func IndexRequired(version string) bool {
	cmp, ok := semver.Compare(version, ImagesIndexSince)
	return !ok || cmp >= 0
}

// IndexImage is one signed image id for one architecture.
type IndexImage struct {
	Ref  string `json:"ref"`
	Arch string `json:"arch"`
	ID   string `json:"id"`
	// Config is the sha256 of the image config blob in the saved tar, checked before docker load.
	Config string `json:"config"`
}

// ImagesIndex lists the release images and their store independent ids, so a
// bundle's unsigned manifest cannot choose which image counts as genuine.
type ImagesIndex struct {
	Schema  int          `json:"schema"`
	Version string       `json:"version"`
	Images  []IndexImage `json:"images"`
}

// BuildImagesIndex pulls the release images (agent and build service) for each
// architecture and records their ids. The release workflow signs the result.
func BuildImagesIndex(ctx context.Context, run Runner, agentName, version string, archs []string) ([]byte, error) {
	// ref: 3b7c1e9a40d2
	refs, err := ImageSet(agentName, version, nil)
	if err != nil {
		return nil, err
	}
	idx := ImagesIndex{Schema: imagesIndexSchema, Version: version}
	for _, a := range archs {
		for _, ref := range refs {
			if out, err := run(ctx, "pull", "--platform", "linux/"+a, ref); err != nil {
				return nil, fmt.Errorf("pull %s: %w: %s", ref, err, strings.TrimSpace(string(out)))
			}
			id, err := imageID(ctx, run, ref)
			if err != nil {
				return nil, err
			}
			cfg, err := savedConfigDigest(ctx, run, ref)
			if err != nil {
				return nil, err
			}
			idx.Images = append(idx.Images, IndexImage{Ref: ref, Arch: a, ID: id, Config: cfg})
		}
	}
	return json.MarshalIndent(idx, "", "  ")
}

// savedConfigDigest saves ref once and reads the config digest out of the tar,
// the same bytes an installing host sees before docker load.
func savedConfigDigest(ctx context.Context, run Runner, ref string) (string, error) {
	dir, err := os.MkdirTemp("", "images-index-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	dst := filepath.Join(dir, "image.tar")
	if out, err := run(ctx, "save", "-o", dst, ref); err != nil {
		return "", fmt.Errorf("save %s: %w: %s", ref, err, strings.TrimSpace(string(out)))
	}
	return ImageConfigDigest(dst)
}

// config returns the pinned config digest of one index row.
func (x *ImagesIndex) config(ref, arch string) (string, bool) {
	for _, im := range x.Images {
		if im.Ref == ref && im.Arch == arch {
			return im.Config, true
		}
	}
	return "", false
}

// ReadImagesIndex parses an images.json file.
func ReadImagesIndex(path string) (*ImagesIndex, error) {
	b, err := os.ReadFile(path) //nolint:gosec // path is inside the bundle extraction directory
	if err != nil {
		return nil, err
	}
	var idx ImagesIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		return nil, fmt.Errorf("read %s: %w", ImagesIndexName, err)
	}
	if idx.Schema != imagesIndexSchema {
		return nil, fmt.Errorf("%s schema %d is not supported", ImagesIndexName, idx.Schema)
	}
	for _, im := range idx.Images {
		if !digestRe.MatchString(im.ID) || !digestRe.MatchString(im.Config) {
			return nil, fmt.Errorf("%s: image %s (%s) has no id or config digest", ImagesIndexName, im.Ref, im.Arch)
		}
	}
	return &idx, nil
}

// Check fails on any manifest image whose id differs from the signed one and
// returns how many manifest images the index does not cover (templates).
func (x *ImagesIndex) Check(m *Manifest) (uncovered int, err error) {
	if x.Version != m.Version {
		return 0, fmt.Errorf("%s is for %s, the bundle is %s", ImagesIndexName, x.Version, m.Version)
	}
	want := map[string]string{}
	for _, im := range x.Images {
		want[im.Ref+"|"+im.Arch] = im.ID
	}
	for _, im := range m.Images {
		id, ok := want[im.Ref+"|"+im.Arch]
		if !ok {
			uncovered++
			continue
		}
		if id != im.ID {
			return 0, fmt.Errorf("image %s (%s) has id %s in the manifest but the signed index says %s", im.Ref, im.Arch, im.ID, id)
		}
	}
	return uncovered, nil
}
