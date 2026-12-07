package supplychain

import (
	"sort"
	"strings"
)

// PackageChange is one package whose version set differs between two SBOMs.
type PackageChange struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"`
	From string `json:"from"`
	To   string `json:"to"`
}

// PackageDiff lists what an SBOM gained, lost and changed against an earlier one.
// Truncated is true when any list was cut at the limit, so a count is a floor.
type PackageDiff struct {
	Added     []Package       `json:"added"`
	Removed   []Package       `json:"removed"`
	Changed   []PackageChange `json:"changed"`
	Truncated bool            `json:"truncated"`
}

// DiffPackages compares two package lists by name and type, ignoring order.
// A package present in both with a different version set is changed. Each list
// is sorted and cut to limit entries (limit <= 0 means no cut).
func DiffPackages(from, to []Package, limit int) PackageDiff {
	// ref: 4cdfad54ee28
	type key struct{ name, typ string }
	versions := func(pkgs []Package) map[key][]string {
		m := map[key][]string{}
		for _, p := range pkgs {
			k := key{strings.ToLower(p.Name), p.Type}
			if !containsString(m[k], p.Version) {
				m[k] = append(m[k], p.Version)
			}
		}
		for _, v := range m {
			sort.Strings(v)
		}
		return m
	}
	names := func(pkgs []Package) map[key]string {
		m := map[key]string{}
		for _, p := range pkgs {
			m[key{strings.ToLower(p.Name), p.Type}] = p.Name
		}
		return m
	}
	fv, tv, tn, fn := versions(from), versions(to), names(to), names(from)
	d := PackageDiff{Added: []Package{}, Removed: []Package{}, Changed: []PackageChange{}}
	for k, v := range tv {
		old, ok := fv[k]
		switch {
		case !ok:
			for _, ver := range v {
				d.Added = append(d.Added, Package{Name: tn[k], Version: ver, Type: k.typ})
			}
		case strings.Join(old, ", ") != strings.Join(v, ", "):
			d.Changed = append(d.Changed, PackageChange{Name: tn[k], Type: k.typ, From: strings.Join(old, ", "), To: strings.Join(v, ", ")})
		}
	}
	for k, v := range fv {
		if _, ok := tv[k]; !ok {
			for _, ver := range v {
				d.Removed = append(d.Removed, Package{Name: fn[k], Version: ver, Type: k.typ})
			}
		}
	}
	byName := func(a, b Package) bool {
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Version < b.Version
	}
	sort.Slice(d.Added, func(i, j int) bool { return byName(d.Added[i], d.Added[j]) })
	sort.Slice(d.Removed, func(i, j int) bool { return byName(d.Removed[i], d.Removed[j]) })
	sort.Slice(d.Changed, func(i, j int) bool { return d.Changed[i].Name < d.Changed[j].Name })
	if limit > 0 {
		d.Truncated = len(d.Added) > limit || len(d.Removed) > limit || len(d.Changed) > limit
		d.Added, d.Removed, d.Changed = capList(d.Added, limit), capList(d.Removed, limit), capList(d.Changed, limit)
	}
	return d
}

func capList[T any](l []T, n int) []T {
	if len(l) > n {
		return l[:n]
	}
	return l
}

func containsString(l []string, s string) bool {
	for _, v := range l {
		if v == s {
			return true
		}
	}
	return false
}
