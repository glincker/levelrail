package policy

import (
	"fmt"
	"slices"
	"strings"
)

// Codes of the refused license rule.
const (
	CodeLicenseRefused = "policy_license_refused"
	// CodeLicenseListUnreadable is the fail-closed code for a stored package list that cannot be read.
	CodeLicenseListUnreadable = "policy_license_list_unreadable"
	// CodeLicenseListMissing only ever warns: the first deploy of an image has no list yet.
	CodeLicenseListMissing = "policy_license_list_missing"
)

const maxNamedLicensePackages = 5

// LicensedPackage is one package of the image with its license id or SPDX expression.
type LicensedPackage struct {
	Name    string
	Version string
	License string
}

// LicenseState is the package list collected for the image being deployed.
type LicenseState struct {
	// Unreadable means a list exists but could not be read; the rule fails closed.
	Unreadable bool
	// Missing means the rule is on but no list was collected for the image.
	Missing  bool
	Packages []LicensedPackage
}

// evalLicenses flags packages whose license leaves no choice outside the refused
// list. An image with no collected package list is reported but never blocked.
func evalLicenses(r Rule, s Subject) []Violation {
	v := s.Licenses
	if v == nil {
		return nil
	}
	if v.Unreadable {
		return []Violation{{Code: CodeLicenseListUnreadable,
			Message:    "the package license list could not be read, so refused licenses could not be checked",
			NextAction: "Deploy again. If it keeps failing, rebuild the image so a new package list is collected."}}
	}
	if v.Missing {
		return []Violation{{Code: CodeLicenseListMissing, Mode: ModeWarn,
			Message:    "no package list was collected for this image, so refused licenses were not checked",
			NextAction: "Turn on SBOM collection for the app and deploy again."}}
	}
	var named []string
	for _, p := range v.Packages {
		if licenseRefused(p.License, r.Values) {
			name := p.Name
			if p.Version != "" {
				name += "@" + p.Version
			}
			named = append(named, name+" ("+p.License+")")
		}
	}
	if len(named) == 0 {
		return nil
	}
	slices.Sort(named)
	named = slices.Compact(named)
	total := len(named)
	list := strings.Join(named[:min(total, maxNamedLicensePackages)], ", ")
	if total > maxNamedLicensePackages {
		list += fmt.Sprintf(" and %d more", total-maxNamedLicensePackages)
	}
	return []Violation{{Code: CodeLicenseRefused,
		Message:    "packages with a refused license: " + list,
		NextAction: "Replace or upgrade these packages and build the image again, or have an admin allow this rule for the app for a limited time."}}
}

// licenseRefused reads an SPDX expression: OR is refused only when every choice
// is, AND when any part is. Lists that are not SPDX ("GPL-3.0, MIT") are refused when any entry is.
func licenseRefused(license string, refused []string) bool {
	if license == "" {
		return false
	}
	match := func(id string) bool {
		base := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(id, "+"), "-only"), "-or-later")
		return slices.ContainsFunc(refused, func(r string) bool {
			r = strings.TrimSpace(r)
			return strings.EqualFold(r, id) || strings.EqualFold(r, base)
		})
	}
	if match(license) {
		return true
	}
	p := &licenseExpr{tokens: strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ").Replace(license)), match: match}
	// Entries with only a space between them ("GPL-3.0 MIT") are each read on their own.
	for p.pos < len(p.tokens) {
		if p.or() {
			return true
		}
	}
	parts := strings.FieldsFunc(license, func(c rune) bool { return strings.ContainsRune(",/;", c) })
	if len(parts) > 1 {
		return slices.ContainsFunc(parts, func(part string) bool {
			return licenseRefused(strings.TrimSpace(part), refused)
		})
	}
	// Words left over mean it is not an SPDX expression: any refused word refuses it.
	return p.pos < len(p.tokens) && slices.ContainsFunc(p.tokens, func(t string) bool {
		return match(strings.Trim(t, ",/;"))
	})
}

type licenseExpr struct {
	tokens []string
	pos    int
	match  func(string) bool
}

func (p *licenseExpr) take(word string) bool {
	if p.pos < len(p.tokens) && strings.EqualFold(p.tokens[p.pos], word) {
		p.pos++
		return true
	}
	return false
}

func (p *licenseExpr) or() bool {
	hit := p.and()
	for p.take("OR") {
		next := p.and()
		hit = hit && next
	}
	return hit
}

func (p *licenseExpr) and() bool {
	hit := p.atom()
	for p.take("AND") {
		next := p.atom()
		hit = hit || next
	}
	return hit
}

func (p *licenseExpr) atom() bool {
	if p.take("(") {
		hit := p.or()
		p.take(")")
		return hit
	}
	if p.pos >= len(p.tokens) {
		return false
	}
	id := p.tokens[p.pos]
	p.pos++
	// An exception only widens what the license permits, the id still decides.
	if p.take("WITH") {
		p.pos++
	}
	return p.match(id)
}
