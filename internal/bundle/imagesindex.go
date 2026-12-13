package bundle

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// Names of the signed image id index a release publishes after its images.
const (
	ImagesIndexName    = "images.json"
	ImagesIndexSigName = "images.json.sigstore.json"
	imagesIndexSchema  = 1
)

// IndexImage is one signed image id for one architecture.
type IndexImage struct {
	Ref  string `json:"ref"`
	Arch string `json:"arch"`
	ID   string `json:"id"`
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
func BuildImagesIndex(ctx context.Context, run Runner, version string, archs []string) ([]byte, error) {
	// ref: 3b7c1e9a40d2
	refs, err := ImageSet(version, nil)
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
			idx.Images = append(idx.Images, IndexImage{Ref: ref, Arch: a, ID: id})
		}
	}
	return json.MarshalIndent(idx, "", "  ")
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
