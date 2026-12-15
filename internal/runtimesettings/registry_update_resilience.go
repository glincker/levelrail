package runtimesettings

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Keys that keep automatic updates reliable when the release source is slow or blocked.
const (
	KeyUpdatesCheckBackoffMax  = "updates.check_backoff_max"
	KeyUpdatesCheckAlertAfter  = "updates.check_alert_after"
	KeyUpdatesFallbackBaseURL  = "updates.fallback_release_base_url"
	KeyUpdatesFallbackMirrors  = "updates.fallback_mirrors"
	KeyUpdatesFallbackMax      = "updates.fallback_mirrors_max"
	updatesCheckBackoffMaxFlor = time.Minute
	updatesCheckBackoffMaxCeil = 72 * time.Hour
)

func init() {
	Register(Definition{
		Key: KeyUpdatesCheckBackoffMax, Category: CategoryDeploys, Kind: KindDuration, Default: "6h",
		Apply: ApplyLive, CheckValue: durationRangeCheck(updatesCheckBackoffMaxFlor, updatesCheckBackoffMaxCeil),
		Title:       "Update check retry ceiling",
		Description: "When looking for a release fails, the wait before the next try doubles from one minute up to this value, from 1m to 72h. A successful check resets it.",
	})
	Register(Definition{
		Key: KeyUpdatesCheckAlertAfter, Category: CategoryDeploys, Kind: KindInt, Default: "5",
		Apply: ApplyLive, CheckValue: intRangeCheck(1, 100),
		Title:       "Update check failures before an alert",
		Description: "How many checks in a row may fail before an alert is sent through your notification channels, from 1 to 100. One alert is sent per streak, and another when checks recover.",
	})
	Register(Definition{
		Key: KeyUpdatesFallbackBaseURL, Category: CategoryDeploys, Kind: KindString, Default: "",
		Apply: ApplyLive, CheckValue: fallbackBaseURLCheck,
		Title:       "Fallback release download URL",
		Description: "An https mirror laid out like the primary release downloads (base/tag/asset), tried only when the primary download fails. A release from the mirror must carry a valid signature. Its latest.json file also names the newest tag when github.com is blocked. Empty means no fallback. It is always the first entry of updates.fallback_mirrors. The next upgrade uses a changed value.",
	})
	Register(Definition{
		Key: KeyUpdatesFallbackMirrors, Category: CategoryDeploys, Kind: KindStringList, Default: "",
		Env: "APP_UPDATES_FALLBACK_MIRRORS", Apply: ApplyLive, CheckItem: MirrorEntryCheck,
		Title:       "Ordered fallback release mirrors",
		Description: "Ordered https download bases (base/tag/asset), each optionally followed by | and the URL of its latest.json, tried in turn when the primary download or release check fails, for example https://codeberg.org/glinr/levelrail/releases/download|https://codeberg.org/glinr/levelrail/raw/branch/mirror-meta/latest.json. Every release from a mirror must carry a valid signature. Empty means no mirrors. The environment variable only seeds the default and must be a JSON array because URLs contain colons. The next upgrade uses a changed value.",
	})
	Register(Definition{
		Key: KeyUpdatesFallbackMax, Category: CategoryDeploys, Kind: KindInt, Default: "4",
		Env: "APP_UPDATES_FALLBACK_MIRRORS_MAX", Apply: ApplyLive, CheckValue: intRangeCheck(1, 16),
		Title:       "Most fallback release mirrors tried",
		Description: "How many entries of the fallback mirror list are tried, counting updates.fallback_release_base_url, from 1 to 16. Later entries are ignored so a long list cannot stall an upgrade.",
	})
}

func fallbackBaseURLCheck(canonical string) error {
	v := strings.TrimSpace(canonical)
	if v == "" {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return fmt.Errorf("value must be an https URL without credentials, or empty")
	}
	return nil
}

// MirrorEntry is one fallback mirror: the download base and, when the listing
// lives elsewhere, the URL of its latest.json.
type MirrorEntry struct {
	Base      string
	Discovery string
}

// ParseMirrorEntry splits base|discovery and applies the https and no
// credentials rule to both parts.
func ParseMirrorEntry(item string) (MirrorEntry, error) {
	base, disc, _ := strings.Cut(strings.TrimSpace(item), "|")
	base, disc = strings.TrimSpace(base), strings.TrimSpace(disc)
	if base == "" {
		return MirrorEntry{}, fmt.Errorf("entry needs a download base URL")
	}
	for _, v := range []string{base, disc} {
		if v == "" {
			continue
		}
		u, err := url.Parse(v)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return MirrorEntry{}, fmt.Errorf("each URL must be https without credentials")
		}
	}
	return MirrorEntry{Base: base, Discovery: disc}, nil
}

// MirrorEntryCheck validates one list item.
func MirrorEntryCheck(item string) error {
	_, err := ParseMirrorEntry(item)
	return err
}

// FallbackMirrors merges the single legacy setting (always first) with the
// ordered list, drops invalid and repeated entries and caps the result at limit.
func FallbackMirrors(single string, list []string, limit int) []MirrorEntry {
	var out []MirrorEntry
	seen := map[string]bool{}
	add := func(item string) {
		e, err := ParseMirrorEntry(item)
		if err != nil || seen[e.Base] {
			return
		}
		seen[e.Base] = true
		out = append(out, e)
	}
	if strings.TrimSpace(single) != "" {
		add(single)
	}
	for _, it := range list {
		add(it)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// FallbackMirrorsFrom reads the live settings and returns the merged mirror list.
func FallbackMirrorsFrom(ctx context.Context, s *Service) []MirrorEntry {
	if s == nil {
		return nil
	}
	return FallbackMirrors(s.String(ctx, KeyUpdatesFallbackBaseURL), s.List(ctx, KeyUpdatesFallbackMirrors), s.Int(ctx, KeyUpdatesFallbackMax))
}
