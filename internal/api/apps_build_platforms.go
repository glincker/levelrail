package api

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// Reasons an image for several CPU types cannot be built now.
const (
	platformsRegistryOff      = "registry_off"
	platformsTransferOff      = "transfer_off"
	platformsRegistryKey      = "registry_key"
	platformsRegistryStarting = "registry_starting"
)

// platformsBlocked names what is missing before builds can push the parts of one image to the built-in registry.
func (rt *Router) platformsBlocked(ctx context.Context) (string, error) {
	// ref: 976e6fa2ee76
	if rt.registry == nil {
		return platformsRegistryOff, nil
	}
	rs, err := rt.registry.GetRegistrySettings(ctx)
	if err != nil {
		return "", fmt.Errorf("load registry settings: %w", err)
	}
	if !rs.Enabled || rs.Host == "" {
		return platformsRegistryOff, nil
	}
	if rt.runtimeSettings == nil {
		return platformsTransferOff, nil
	}
	mode, err := build.ParseTransferMode(rt.runtimeSettings.String(ctx, runtimesettings.KeyBuildTransferMode))
	if err != nil || mode != build.TransferRegistry {
		return platformsTransferOff, nil
	}
	if rt.registryToken == nil {
		return platformsRegistryKey, nil
	}
	if rt.registryTokenActive == nil || !rt.registryTokenActive() {
		return platformsRegistryStarting, nil
	}
	return "", nil
}

func platformsBlockedMessage(reason string) string {
	const head = "one image for several CPU types needs the built-in registry: "
	switch reason {
	case platformsRegistryOff:
		return head + "no registry is set up. Turn it on under Settings, Registry"
	case platformsTransferOff:
		return head + "builds do not push to it yet. Set " + runtimesettings.KeyBuildTransferMode + " to registry"
	case platformsRegistryKey:
		return head + "it has no signing key for build pushes. Set APP_REGISTRY_TOKEN_KEY_FILE to a P-256 private key file and restart the control plane"
	}
	return head + "it does not accept build pushes yet. Check that the dashboard has a public address, then try again"
}
