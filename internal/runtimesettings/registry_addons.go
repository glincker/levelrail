package runtimesettings

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Keys for the signed add-on platform (language, theme and template data packs).
const (
	KeyAddonsEnabled        = "addons.enabled"
	KeyAddonsIndexURL       = "addons.index_url"
	KeyAddonsMaxPackMB      = "addons.max_pack_mb"
	KeyAddonsIndexMaxAgeHrs = "addons.index_max_age_hours"
	KeyAddonsKeepVersions   = "addons.keep_versions"
	KeyAddonsAutoUpdate     = "addons.auto_update_data_packs"
	KeyAddonsTrustedRoots   = "addons.trusted_roots"
	KeyAddonsUpdateHours    = "addons.update_interval_hours"
)

func addonsIndexURLCheck(v string) error {
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("must be empty or an https URL without credentials")
	}
	return nil
}

func addonsRootCheck(item string) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(item))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return fmt.Errorf("must be a base64 ed25519 public key (32 raw bytes)")
	}
	return nil
}

func init() {
	cat := CategoryExperimental
	Register(Definition{
		Key: KeyAddonsEnabled, Category: cat, Kind: KindBool, Default: "false", Env: "APP_ADDONS_ENABLED", Apply: ApplyLive,
		Title:       "Add-ons: enabled",
		Description: "Serves installed signed data packs such as extra languages. Off by default, and while it is off the add-on routes answer 404.",
	})
	Register(Definition{
		Key: KeyAddonsIndexURL, Category: cat, Kind: KindString, Default: "", Env: "APP_ADDONS_INDEX_URL", Apply: ApplyLive,
		CheckValue:  addonsIndexURLCheck,
		Title:       "Add-ons: index URL",
		Description: "HTTPS address of the signed add-on index. Empty means no index is fetched. The next index check uses a changed value.",
	})
	registerLimit(Definition{
		Key: KeyAddonsMaxPackMB, Category: cat, Default: "32", Env: "APP_ADDONS_MAX_PACK_MB", Apply: ApplyLive,
		Title:       "Add-ons: largest pack",
		Description: "Most megabytes one add-on pack may carry. From 1 to 64. The next install or read uses a changed value.",
	}, 1, 64)
	registerLimit(Definition{
		Key: KeyAddonsIndexMaxAgeHrs, Category: cat, Default: "336", Env: "APP_ADDONS_INDEX_MAX_AGE_HOURS", Apply: ApplyLive,
		Title:       "Add-ons: index max age",
		Description: "Hours after which a signed index is treated as stale and refused. From 1 to 8760. The next index check uses a changed value.",
	}, 1, 8760)
	registerLimit(Definition{
		Key: KeyAddonsKeepVersions, Category: cat, Default: "2", Env: "APP_ADDONS_KEEP_VERSIONS", Apply: ApplyLive,
		Title:       "Add-ons: versions kept",
		Description: "Versions of each add-on kept on disk, the current one included, so a rollback stays possible. From 1 to 10.",
	}, 1, 10)
	Register(Definition{
		Key: KeyAddonsAutoUpdate, Category: cat, Kind: KindBool, Default: "false", Env: "APP_ADDONS_AUTO_UPDATE_DATA_PACKS", Apply: ApplyLive,
		Title:       "Add-ons: update data packs automatically",
		Description: "Installs newer signed versions of data-only packs by itself. Off by default, every update is still verified against the signed index.",
	})
	registerLimit(Definition{
		Key: KeyAddonsUpdateHours, Category: cat, Default: "24", Env: "APP_ADDONS_UPDATE_INTERVAL_HOURS", Apply: ApplyLive,
		Title:       "Add-ons: update check interval",
		Description: "Hours between automatic data pack update checks, used only while automatic updates are on. From 1 to 720. The next wait uses a changed value.",
	}, 1, 720)
	Register(Definition{
		Key: KeyAddonsTrustedRoots, Category: cat, Kind: KindStringList, Default: "", Env: "APP_ADDONS_TRUSTED_ROOTS", Apply: ApplyLive,
		CheckItem:   addonsRootCheck,
		Title:       "Add-ons: trusted index roots",
		Description: "Base64 ed25519 public keys you trust to sign the add-on index, on top of the keys built into this release. No key is built in yet, so the index is refused until you add one here. The next index check uses a changed list.",
	})
}

// AddonsLimits is the add-on platform's operator tunables in plain units.
type AddonsLimits struct {
	Enabled      bool
	IndexURL     string
	MaxPackBytes int64
	IndexMaxAge  time.Duration
	Keep         int
	AutoUpdate   bool
	UpdateEvery  time.Duration
	TrustedRoots []string
}

// ReadAddonsLimits reads every add-on setting, with the int limits forced into their safe range.
func (s *Service) ReadAddonsLimits(ctx context.Context) AddonsLimits {
	return AddonsLimits{
		Enabled:      s.Bool(ctx, KeyAddonsEnabled),
		IndexURL:     s.String(ctx, KeyAddonsIndexURL),
		MaxPackBytes: int64(s.Limit(ctx, KeyAddonsMaxPackMB)) << 20,
		IndexMaxAge:  time.Duration(s.Limit(ctx, KeyAddonsIndexMaxAgeHrs)) * time.Hour,
		Keep:         s.Limit(ctx, KeyAddonsKeepVersions),
		AutoUpdate:   s.Bool(ctx, KeyAddonsAutoUpdate),
		UpdateEvery:  time.Duration(s.Limit(ctx, KeyAddonsUpdateHours)) * time.Hour,
		TrustedRoots: s.List(ctx, KeyAddonsTrustedRoots),
	}
}
