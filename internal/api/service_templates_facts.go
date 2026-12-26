package api

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/catalog"
	"github.com/glincker/levelrail/internal/version"
)

// templateListing says who stands behind a catalog entry.
type templateListing struct {
	By        string `json:"by"`
	VendorOrg string `json:"vendor_org,omitempty"`
}

// templateFacts are the marketplace facts shared by the list item and the
// detail. Every field is optional so older clients keep working, and
// hosted_use is deliberately absent.
type templateFacts struct {
	License      *catalog.License      `json:"license,omitempty"`
	Listing      *templateListing      `json:"listing,omitempty"`
	Trust        *catalog.Trust        `json:"trust,omitempty"`
	Verification *catalog.Verification `json:"verification,omitempty"`
	Arch         map[string]string     `json:"arch,omitempty"`
	// Status is active, deprecated or yanked; a deprecated entry stays listed and installable.
	Status       string `json:"status,omitempty"`
	StatusReason string `json:"status_reason,omitempty"`
	ReplacedBy   string `json:"replaced_by,omitempty"`
	// Preview marks a catalog entry with no real-engine pass yet; it stays installable.
	Preview bool `json:"preview,omitempty"`
	// NeedsDomain is true when the entry is reached only through a domain, so it does not work on a bare IP.
	NeedsDomain bool `json:"needs_domain,omitempty"`
	// UpdatedAt is the date the template files last changed, YYYY-MM-DD.
	UpdatedAt string `json:"updated_at,omitempty"`
	// AddedIn is the release that first shipped the template, without the leading v.
	AddedIn string `json:"added_in,omitempty"`
	// NewInVersion is true when that release is the running one.
	NewInVersion bool `json:"new_in_version,omitempty"`
}

func factsFor(tpl catalog.Template) templateFacts {
	m, ok := catalog.MarketplaceByID(tpl.ID)
	if !ok {
		return templateFacts{}
	}
	addedIn, isNew := catalog.AddedIn(tpl, version.Version)
	return templateFacts{
		License:      m.License,
		Listing:      &templateListing{By: m.Listing.By, VendorOrg: m.Listing.VendorOrg},
		Trust:        &m.Trust,
		Verification: m.Verification,
		Arch:         m.Arch,
		Status:       m.Status,
		StatusReason: m.StatusReason,
		ReplacedBy:   m.ReplacedBy,
		Preview:      catalog.IsPreview(tpl.ID),
		NeedsDomain:  m.NeedsDomain,
		UpdatedAt:    m.UpdatedAt,
		AddedIn:      addedIn,
		NewInVersion: isNew,
	}
}

// templateListSnapshot holds the list fields that depend only on the catalog
// and the running version, never on the caller, the clock or a setting.
type templateListSnapshot struct {
	first   *catalog.Template
	version string
	entries []templateListEntry
}

type templateListEntry struct {
	item serviceTemplateListItem
}

var templateListCache atomic.Pointer[templateListSnapshot]

// templateListEntries rebuilds when the catalog slice or version changes.
// Callers copy an item before changing it.
func templateListEntries() []templateListEntry {
	tpls := catalog.Templates()
	if len(tpls) == 0 {
		return nil
	}
	if c := templateListCache.Load(); c != nil && c.first == &tpls[0] && len(c.entries) == len(tpls) && c.version == version.Version {
		return c.entries
	}
	c := &templateListSnapshot{first: &tpls[0], version: version.Version, entries: make([]templateListEntry, len(tpls))}
	for i, tpl := range tpls {
		needsDB, hasVol := templateResourceHints(tpl.Compose)
		_, verified := catalog.VerifiedFor(tpl)
		c.entries[i].item = serviceTemplateListItem{
			ID:                     tpl.ID,
			Name:                   tpl.Name,
			Slogan:                 tpl.Slogan,
			Description:            tpl.Description,
			Category:               tpl.Category,
			Tags:                   tpl.Tags(),
			DocumentationURL:       tpl.DocumentationURL,
			RecommendedMemoryBytes: tpl.RecommendedMemoryBytes,
			RequiresGPU:            tpl.RequiresGPU,
			Icon:                   manifestIcon(tpl.Manifest),
			Installable:            tpl.Manifest != nil,
			NeedsDatabase:          needsDB,
			HasVolume:              hasVol,
			Verified:               verified,
			templateFacts:          factsFor(tpl),
		}
	}
	templateListCache.Store(c)
	return c.entries
}

// publicManifest drops hosted_use, which is catalog bookkeeping and not shown to users.
func publicManifest(m *catalog.Manifest) *catalog.Manifest {
	if m == nil || m.HostedUse == "" {
		return m
	}
	c := *m
	c.HostedUse = ""
	return &c
}

type templateFilter struct {
	licenseClass      string
	verifiedOnly      bool
	arch              string
	includeDeprecated bool
	needsDomain       *bool
	tag               string
}

var licenseClasses = map[string]bool{
	catalog.ClassPermissive: true, catalog.ClassCopyleft: true, catalog.ClassNetworkCopyleft: true,
	catalog.ClassSourceAvailable: true, catalog.ClassProprietary: true,
}

// parseTemplateFilter reads the optional list filters; nothing is hidden unless asked.
func parseTemplateFilter(r *http.Request) (templateFilter, string) {
	q := r.URL.Query()
	f := templateFilter{licenseClass: q.Get("license_class"), arch: q.Get("arch"), includeDeprecated: true}
	if f.licenseClass != "" && !licenseClasses[f.licenseClass] {
		return f, "license_class must be permissive, copyleft, network-copyleft, source-available or proprietary"
	}
	if f.arch != "" && f.arch != "amd64" && f.arch != "arm64" {
		return f, "arch must be amd64 or arm64"
	}
	f.tag = strings.ToLower(strings.TrimSpace(q.Get("tag")))
	var nd bool
	for _, p := range []struct {
		name string
		dst  *bool
	}{{"verified", &f.verifiedOnly}, {"include_deprecated", &f.includeDeprecated}, {"needs_domain", &nd}} {
		switch strings.ToLower(q.Get(p.name)) {
		case "":
		case "true", "1":
			*p.dst = true
		case "false", "0":
			*p.dst = false
		default:
			return f, p.name + " must be true or false"
		}
	}
	if q.Get("needs_domain") != "" {
		f.needsDomain = &nd
	}
	return f, ""
}

// keepTag passes everything when no tag filter is set.
func (f templateFilter) keepTag(tags []string) bool {
	if f.tag == "" {
		return true
	}
	return slices.Contains(tags, f.tag)
}

func (f templateFilter) keep(facts templateFacts) bool {
	if f.licenseClass != "" && (facts.License == nil || facts.License.Class != f.licenseClass) {
		return false
	}
	if f.verifiedOnly && (facts.Trust == nil || facts.Trust.Level == catalog.TrustListed) {
		return false
	}
	if f.needsDomain != nil && facts.NeedsDomain != *f.needsDomain {
		return false
	}
	if f.arch != "" {
		if s := facts.Arch[f.arch]; s != "tested" && s != "published" {
			return false
		}
	}
	return f.includeDeprecated || facts.Status == "" || facts.Status == catalog.StatusActive
}
