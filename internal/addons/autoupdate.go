package addons

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/kit/semver"
)

// dataPackKinds are the kinds an unattended update may touch; a future code kind is never in this set.
var dataPackKinds = map[string]bool{
	KindLanguage: true, KindTheme: true, KindTemplatePack: true, KindDocs: true, KindBackground: true,
}

// Updated is one add-on moved to a newer version.
type Updated struct {
	ID, Kind, From, To string
}

// UpdateResult reports one auto-update pass.
type UpdateResult struct {
	Sequence int64
	Updated  []Updated
	Swept    []Swept
	// Failed holds per add-on install errors; one failure never stops the others.
	Failed map[string]error
}

// AutoUpdate refreshes the signed index, applies revocations, then installs newer listed versions of installed
// data packs. A refresh that fails verification or is stale returns the error and changes nothing.
func (c *Client) AutoUpdate(ctx context.Context, st *Store, indexURL string, roots []ed25519.PublicKey, lim Limits) (UpdateResult, error) {
	var res UpdateResult
	idx, err := c.Refresh(ctx, indexURL, roots, lim)
	if err != nil {
		return res, fmt.Errorf("refresh index: %w", err)
	}
	res.Sequence = idx.Sequence
	if res.Swept, err = st.Sweep(idx); err != nil {
		return res, fmt.Errorf("sweep revoked: %w", err)
	}
	list, err := st.List()
	if err != nil {
		return res, fmt.Errorf("list installed: %w", err)
	}
	for _, in := range list {
		if !dataPackKinds[in.Kind] {
			continue
		}
		best, ok := newestListed(idx, in)
		if !ok {
			continue
		}
		got, err := c.InstallIfPresent(ctx, st, idx, best.ID, best.Version, lim)
		if errors.Is(err, ErrNotInstalled) {
			continue
		}
		if err != nil {
			if res.Failed == nil {
				res.Failed = map[string]error{}
			}
			res.Failed[in.ID] = err
			continue
		}
		res.Updated = append(res.Updated, Updated{ID: got.ID, Kind: got.Kind, From: in.Version, To: got.Version})
	}
	return res, nil
}

func newestListed(idx Index, in Installed) (IndexEntry, bool) {
	var best IndexEntry
	found := false
	for _, e := range idx.Addons {
		if e.ID != in.ID || e.Kind != in.Kind || !dataPackKinds[e.Kind] {
			continue
		}
		if slices.Contains(in.Previous, e.Version) {
			continue
		}
		if _, rev := idx.IsRevoked(e.ID, e.Version, e.ManifestSHA256); rev {
			continue
		}
		if c, ok := semver.Compare(e.Version, in.Version); !ok || c <= 0 {
			continue
		}
		if found {
			if c, ok := semver.Compare(e.Version, best.Version); !ok || c <= 0 {
				continue
			}
		}
		best, found = e, true
	}
	return best, found
}
