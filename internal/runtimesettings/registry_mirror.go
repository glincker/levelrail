package runtimesettings

import (
	"fmt"
	"net/url"

	"github.com/glincker/levelrail/internal/registrypin"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

// KeyRegistryMirrorPrefix is the pull-through prefix for image pulls.
const KeyRegistryMirrorPrefix = "registry.mirror_prefix"

// KeyRegistryMirrorAllPulls extends the prefix from the agent and BuildKit images to every public pull.
const KeyRegistryMirrorAllPulls = "registry.mirror_all_pulls"

// KeyRegistryMirrorRules maps single upstream registries to their own mirror repository.
const KeyRegistryMirrorRules = "registry.mirror_rules"

// KeyRegistryMirrorCredential names the saved registry credential sent to the mirror.
const KeyRegistryMirrorCredential = "registry.mirror_credential" //nolint:gosec // a setting key, not a secret

// KeyRegistryMirrorFallbacks orders the registries tried when pulling the agent image.
const KeyRegistryMirrorFallbacks = "registry.mirror_fallbacks"

// KeyDownloadsMirrorURL is the https mirror for on-demand plugin and add-on downloads.
const KeyDownloadsMirrorURL = "downloads.mirror_url"

func downloadsMirrorCheck(v string) error {
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("must be empty or an https URL without credentials or a query")
	}
	return nil
}

func init() {
	Register(Definition{
		Key: KeyDownloadsMirrorURL, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_DOWNLOADS_MIRROR_URL", Apply: ApplyLive,
		CheckValue:  downloadsMirrorCheck,
		Title:       "Download mirror",
		Description: "HTTPS base tried first for plugin and add-on downloads, as base/host/path, for example https://art.example.com/generic. The original address is the fallback, signatures are checked as usual and no credentials are sent. A mirror on a private address also needs APP_NOTIFY_ALLOW_PRIVATE_NETWORKS.",
	})
	Register(Definition{
		Key: KeyRegistryMirrorPrefix, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_REGISTRY_MIRROR_PREFIX", Apply: ApplyLive,
		CheckValue:  registrypin.Validate,
		Title:       "Image mirror prefix",
		Description: "A hostname, with an optional path and no scheme, put in front of the registry host when pulling the node agent and BuildKit images, for example art.example.com/remote. Turn on registry.mirror_all_pulls to use it for every public pull. Digest pins are kept. Empty pulls directly. The environment variable only seeds the default.",
	})
	Register(Definition{
		Key: KeyRegistryMirrorAllPulls, Category: CategoryDeploys, Kind: KindBool, Default: "false",
		Env: "APP_REGISTRY_MIRROR_ALL_PULLS", Apply: ApplyLive,
		Title:       "Mirror every public pull",
		Description: "When on, registry.mirror_prefix also applies to apps, databases, templates, helper images and build FROM lines. Images with their own registry credential are pulled directly. Off keeps the prefix to the node agent and BuildKit images.",
	})
	Register(Definition{
		Key: KeyRegistryMirrorRules, Category: CategoryDeploys, Kind: KindStringList, Default: "",
		Env: "APP_REGISTRY_MIRROR_RULES", Apply: ApplyLive,
		CheckItem:   registrypin.ValidateRule,
		Title:       "Image mirror per registry",
		Description: "registry=host/path entries for mirrors with one repository per upstream, for example docker.io=art.example.com/dockerhub, ghcr.io=art.example.com/ghcr. The path replaces the registry host and wins over the prefix.",
	})
	Register(Definition{
		Key: KeyRegistryMirrorCredential, Category: CategoryDeploys, Kind: KindString, Default: "",
		Env: "APP_REGISTRY_MIRROR_CREDENTIAL", Apply: ApplyLive,
		Title:       "Image mirror login",
		Description: "Name or ID of a saved registry credential whose host is the mirror. It is sent only to the mirror; an app's own credential is never sent there. Empty pulls anonymously.",
	})
	Register(Definition{
		Key: KeyRegistryMirrorFallbacks, Category: CategoryDeploys, Kind: KindStringList, Default: "",
		Env: "APP_REGISTRY_MIRROR_FALLBACKS", Apply: ApplyLive,
		CheckItem:   registrymirror.ValidateFallback,
		Title:       "Registry mirror fallbacks",
		Description: "Ordered host/namespace entries tried in turn when a node pulls the agent image, for example docker.io/levelrail, quay.io/glinr, ghcr.io/glincker. The first entry that pulls wins and is tagged back to the expected name. Empty pulls from ghcr.io only. Read when a node is provisioned; the environment variable only seeds the default.",
	})
}
