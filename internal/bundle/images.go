package bundle

import (
	"fmt"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/build/buildkitd"
	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/provision"
)

// ImageSet lists every image a host needs for this release and the chosen
// templates. Each part reuses the registry that already owns its pin: the
// agent image rule, the BuildKit pin and the template catalog.
func ImageSet(version string, templateIDs []string) ([]string, error) {
	// ref: 0584b795a1e3
	b, err := brand.LoadEmbedded()
	if err != nil {
		return nil, fmt.Errorf("load brand: %w", err)
	}
	refs := map[string]bool{
		provision.AgentImageRef(b.AgentName(), version): true,
		buildkitd.DefaultImageRef:                       true,
	}
	byID := map[string]catalog.Template{}
	for _, t := range catalog.Templates() {
		byID[t.ID] = t
	}
	for _, id := range templateIDs {
		t, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("template %q is not in the catalog", id)
		}
		imgs, ok := catalog.PinnedImages(t)
		if !ok {
			return nil, fmt.Errorf("template %q uses an unpinned image (no tag, latest or a variable), a bundle only carries pinned images", id)
		}
		for _, r := range imgs {
			refs[r] = true
		}
	}
	out := make([]string, 0, len(refs))
	for r := range refs {
		out = append(out, r)
	}
	sort.Strings(out)
	return out, nil
}

// splitRef returns the repository and an optional pinned digest of a ref.
func splitRef(ref string) (repo, digest string, err error) {
	if i := strings.Index(ref, "@"); i > 0 {
		return ref[:i], ref[i+1:], nil
	}
	slash := strings.LastIndex(ref, "/")
	colon := strings.LastIndex(ref, ":")
	if colon <= slash {
		return "", "", fmt.Errorf("image %q has no tag or digest, refusing an unpinned image", ref)
	}
	return ref[:colon], "", nil
}
