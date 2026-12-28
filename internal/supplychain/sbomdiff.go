package supplychain

import (
	"slices"
	"strings"
)

// LicensedChange is a version change with the licenses on both sides.
type LicensedChange struct {
	PackageChange
	FromLicense string `json:"from_license,omitempty"`
	ToLicense   string `json:"to_license,omitempty"`
}

// ReleaseDiff is what a release brings in compared with another one.
type ReleaseDiff struct {
	Added   []Package        `json:"added"`
	Removed []Package        `json:"removed"`
	Changed []LicensedChange `json:"changed"`
	// NewLicenses are licenses no package of the older release had.
	NewLicenses []string `json:"new_licenses"`
	Truncated   bool     `json:"truncated"`
}

// DiffReleases is DiffPackages with licenses: each added package carries its
// own, and licenses not seen before are listed once.
func DiffReleases(from, to []Package, limit int) ReleaseDiff {
	// ref: f3730701373b
	type key struct{ name, typ string }
	licenses := func(pkgs []Package) map[key]string {
		m := map[key]string{}
		for _, p := range pkgs {
			k := key{strings.ToLower(p.Name), p.Type}
			if m[k] == "" {
				m[k] = p.License
			}
		}
		return m
	}
	before, after := licenses(from), licenses(to)
	d := DiffPackages(from, to, limit)
	out := ReleaseDiff{Added: d.Added, Removed: d.Removed, Changed: []LicensedChange{}, NewLicenses: []string{}, Truncated: d.Truncated}
	for i, p := range out.Added {
		out.Added[i].License = after[key{strings.ToLower(p.Name), p.Type}]
	}
	for i, p := range out.Removed {
		out.Removed[i].License = before[key{strings.ToLower(p.Name), p.Type}]
	}
	for _, c := range d.Changed {
		k := key{strings.ToLower(c.Name), c.Type}
		out.Changed = append(out.Changed, LicensedChange{PackageChange: c, FromLicense: before[k], ToLicense: after[k]})
	}
	had := map[string]bool{}
	for _, p := range from {
		had[p.License] = true
	}
	for _, p := range to {
		if p.License != "" && !had[p.License] && !slices.Contains(out.NewLicenses, p.License) {
			out.NewLicenses = append(out.NewLicenses, p.License)
		}
	}
	slices.Sort(out.NewLicenses)
	return out
}
