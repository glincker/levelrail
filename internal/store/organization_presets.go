package store

import (
	"errors"
	"slices"
)

var (
	// ErrInvalidOrgBanner is returned for a banner id outside OrgBannerPresets.
	ErrInvalidOrgBanner = errors.New("store: unknown organization banner")
	// ErrInvalidOrgAccent is returned for an accent id outside OrgAccentPresets.
	ErrInvalidOrgAccent = errors.New("store: unknown organization accent")
)

// Preset defaults, also the column defaults of migration 3379.
const (
	DefaultOrgBanner = "default"
	DefaultOrgAccent = "blue"
)

// OrgBannerPresets and OrgAccentPresets are the allowlists; the UI renders the art for each id.
var (
	OrgBannerPresets = []string{"default", "aurora", "dusk", "grid", "topo", "mesh", "sunrise", "slate", "forest", "ocean", "ember"}
	OrgAccentPresets = []string{"blue", "green", "violet", "amber", "rose", "teal", "slate"}
)

// ValidateOrgBanner accepts an allowlisted banner id.
func ValidateOrgBanner(id string) error {
	if !slices.Contains(OrgBannerPresets, id) {
		return ErrInvalidOrgBanner
	}
	return nil
}

// ValidateOrgAccent accepts an allowlisted accent id.
func ValidateOrgAccent(id string) error {
	if !slices.Contains(OrgAccentPresets, id) {
		return ErrInvalidOrgAccent
	}
	return nil
}

func orgDesignOrDefault(banner, accent string) (string, string) {
	if banner == "" {
		banner = DefaultOrgBanner
	}
	if accent == "" {
		accent = DefaultOrgAccent
	}
	return banner, accent
}
