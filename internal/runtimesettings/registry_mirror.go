package runtimesettings

import "github.com/glincker/levelrail/internal/runtimesettings/registrymirror"

// KeyRegistryMirrorPrefix is the pull-through prefix for the agent and BuildKit images.
const KeyRegistryMirrorPrefix = "registry.mirror_prefix"

// KeyRegistryMirrorFallbacks orders the registries tried when pulling the agent image.
const KeyRegistryMirrorFallbacks = "registry.mirror_fallbacks"

func init() {
	Register(Definition{
		Key: KeyRegistryMirrorPrefix, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_REGISTRY_MIRROR_PREFIX", Apply: ApplyLive,
		CheckValue:  registrymirror.Validate,
		Title:       "Registry mirror prefix",
		Description: "A hostname, with an optional path and no scheme, put in front of the registry host when pulling the node agent and BuildKit images, for example m.daocloud.io. Digest pins are kept. Empty pulls directly. Read when a node is provisioned or the build daemon starts; the environment variable only seeds the default.",
	})
	Register(Definition{
		Key: KeyRegistryMirrorFallbacks, Category: CategoryDeploys, Kind: KindStringList, Default: "",
		Env: "APP_REGISTRY_MIRROR_FALLBACKS", Apply: ApplyLive,
		CheckItem:   registrymirror.ValidateFallback,
		Title:       "Registry mirror fallbacks",
		Description: "Ordered host/namespace entries tried in turn when a node pulls the agent image, for example docker.io/levelrail, quay.io/glinr, ghcr.io/glincker. The first entry that pulls wins and is tagged back to the expected name. Empty pulls from ghcr.io only. Read when a node is provisioned; the environment variable only seeds the default.",
	})
}
