package api

import "github.com/glincker/levelrail/kit/upgrade"

const releaseIncompleteNote = "a newer release exists but is still missing its checksums or signature, so it is not offered yet"

// releaseIncomplete reports a listed release that preflight would refuse for
// lacking checksums or a signature. An empty list means the assets are unknown.
func releaseIncomplete(assets []string) bool {
	// ref: 9f64a0319655
	return len(assets) > 0 && (!hasAsset(assets, upgrade.ChecksumsAsset) || !hasAsset(assets, upgrade.SignatureAsset))
}
