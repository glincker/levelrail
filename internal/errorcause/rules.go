// Package errorcause groups error issues of several apps under a shared cause
// by fixed rules. It only sees what its caller passes in, so a name the reader
// may not see must be left out of the input.
package errorcause

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Cause kinds, one per rule.
const (
	KindDependency = "shared_dependency"
	KindDeploy     = "deploy"
	KindRepository = "repository"
)

// Dependency kinds.
const (
	DependencyDatabase = "database"
	DependencyApp      = "app"
)

// Issue is one open error of one app.
type Issue struct {
	App, Fingerprint, Title string
	FirstSeen               time.Time
}

// Dependency is a managed database or app an error message can name.
type Dependency struct {
	Kind, Name string
	// Hosts are exact host names that can only mean this dependency.
	Hosts []string
}

// Deploy is one build that served an app.
type Deploy struct {
	App, ID, PreviousID, PreviousLabel string
	// Live is when it started to serve; errors before that belong to the build before.
	Live   time.Time
	Latest bool
}

// Input is everything the rules may use.
type Input struct {
	Issues       []Issue
	Dependencies []Dependency
	Deploys      []Deploy
	// Repos maps an app to its repository.
	Repos map[string]string
	// Window bounds how far apart errors of one outage may begin.
	Window time.Duration
	// DeployWindow bounds how long after a deploy went live an error still counts as its doing.
	DeployWindow time.Duration
}

// Cause is one group of issues with the reason they were put together.
type Cause struct {
	ID, Kind string
	// SubjectKind and Subject name the dependency or the deployed app; empty for a repository.
	SubjectKind, Subject string
	Since, Until         time.Time
	Members              []Issue
	Deploy               *Deploy
}

type finder struct {
	issues []Issue
	used   []bool
	causes []Cause
}

// Find applies the rules in order; an issue joins at most one cause.
func Find(in Input) []Cause {
	// ref: ac24367f13b4
	f := &finder{issues: slices.Clone(in.Issues)}
	slices.SortFunc(f.issues, func(a, b Issue) int {
		return cmp.Or(a.FirstSeen.Compare(b.FirstSeen), cmp.Compare(a.App, b.App), cmp.Compare(a.Fingerprint, b.Fingerprint))
	})
	f.used = make([]bool, len(f.issues))
	f.dependencies(in.Dependencies, in.Window)
	f.deploys(in.Deploys, in.DeployWindow)
	f.repositories(in.Repos)
	slices.SortStableFunc(f.causes, func(a, b Cause) int {
		return cmp.Or(cmp.Compare(len(b.Members), len(a.Members)), b.Since.Compare(a.Since), cmp.Compare(a.ID, b.ID))
	})
	return f.causes
}

// add records a cause over the issues at idx, which are in first seen order.
func (f *finder) add(c Cause, idx []int) {
	for _, i := range idx {
		f.used[i] = true
		c.Members = append(c.Members, f.issues[i])
	}
	anchor := c.Members[0]
	c.Since, c.Until = anchor.FirstSeen, c.Members[len(c.Members)-1].FirstSeen
	// The id covers the members, so a group that changed no longer answers to the id a reader saw.
	// It is built from visible members only.
	keys := []string{c.Kind}
	for _, m := range c.Members {
		keys = append(keys, m.App+"/"+m.Fingerprint)
	}
	slices.Sort(keys[1:])
	sum := sha256.Sum256([]byte(strings.Join(keys, "\x00")))
	c.ID = hex.EncodeToString(sum[:6])
	f.causes = append(f.causes, c)
}

func (f *finder) dependencies(deps []Dependency, window time.Duration) {
	deps = slices.Clone(deps)
	// Databases first: an app and its database often share a name.
	slices.SortStableFunc(deps, func(a, b Dependency) int {
		return cmp.Or(cmp.Compare(rank(a.Kind), rank(b.Kind)), cmp.Compare(a.Name, b.Name))
	})
	named := f.namedBy(deps)
	for n, d := range deps {
		var idx []int
		for _, i := range named[n] {
			if !f.used[i] && (d.Kind != DependencyApp || f.issues[i].App != d.Name) {
				idx = append(idx, i)
			}
		}
		for start := 0; start < len(idx); {
			end := start + 1
			for end < len(idx) && f.issues[idx[end]].FirstSeen.Sub(f.issues[idx[start]].FirstSeen) <= window {
				end++
			}
			if end-start > 1 {
				f.add(Cause{Kind: KindDependency, SubjectKind: d.Kind, Subject: d.Name}, idx[start:end])
			}
			start = end
		}
	}
}

// namedBy lists, per dependency, the issues whose title names it. Each title is
// split once and looked up, so the cost does not grow with issues times names.
func (f *finder) namedBy(deps []Dependency) [][]int {
	hosts, names := map[string][]int{}, map[string][]int{}
	for n, d := range deps {
		for _, h := range d.Hosts {
			hosts[strings.ToLower(h)] = append(hosts[strings.ToLower(h)], n)
		}
		names[strings.ToLower(d.Name)] = append(names[strings.ToLower(d.Name)], n)
	}
	out := make([][]int, len(deps))
	add := func(n, i int) {
		if l := len(out[n]); l == 0 || out[n][l-1] != i {
			out[n] = append(out[n], i)
		}
	}
	for i, is := range f.issues {
		eachToken(strings.ToLower(is.Title), func(token, before, after string) {
			for _, n := range hosts[token] {
				add(n, i)
			}
			// A dotted word such as a domain or a file name only matches a known host.
			if strings.Contains(token, ".") {
				return
			}
			// A plain word such as "api" counts only where a host stands.
			if strings.ContainsAny(token, "-_") || hostPosition(before, after) {
				for _, n := range names[token] {
					add(n, i)
				}
			}
		})
	}
	return out
}

func rank(kind string) int {
	if kind == DependencyDatabase {
		return 0
	}
	return 1
}

func (f *finder) deploys(deploys []Deploy, window time.Duration) {
	type group struct {
		deploy Deploy
		idx    []int
	}
	var order []string
	groups := map[string]*group{}
	for i, is := range f.issues {
		if f.used[i] {
			continue
		}
		var best *Deploy
		for n := range deploys {
			d := &deploys[n]
			if d.App != is.App || is.FirstSeen.Before(d.Live) || is.FirstSeen.After(d.Live.Add(window)) {
				continue
			}
			if best == nil || d.Live.After(best.Live) {
				best = d
			}
		}
		if best == nil {
			continue
		}
		key := best.App + "\x00" + best.ID
		if groups[key] == nil {
			groups[key] = &group{deploy: *best}
			order = append(order, key)
		}
		groups[key].idx = append(groups[key].idx, i)
	}
	for _, key := range order {
		g := groups[key]
		f.add(Cause{Kind: KindDeploy, SubjectKind: DependencyApp, Subject: g.deploy.App, Deploy: &g.deploy}, g.idx)
	}
}

func (f *finder) repositories(repos map[string]string) {
	var order []string
	groups := map[string][]int{}
	for i, is := range f.issues {
		repo := repos[is.App]
		if f.used[i] || repo == "" {
			continue
		}
		key := repo + "\x00" + normalizeTitle(is.Title)
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = append(groups[key], i)
	}
	for _, key := range order {
		idx := groups[key]
		if slices.ContainsFunc(idx, func(i int) bool { return f.issues[i].App != f.issues[idx[0]].App }) {
			f.add(Cause{Kind: KindRepository}, idx)
		}
	}
}

// normalizeTitle drops numbers, so ids and ports do not split one error in two.
func normalizeTitle(s string) string {
	var b strings.Builder
	digits := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsDigit(r) {
			if !digits {
				b.WriteByte('#')
			}
			digits = true
			continue
		}
		digits = false
		b.WriteRune(r)
	}
	return b.String()
}

func hostRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.'
}

// eachToken calls fn for every host shaped word of text with what surrounds it.
func eachToken(text string, fn func(token, before, after string)) {
	start := -1
	for i, r := range text + " " {
		if hostRune(r) {
			if start < 0 {
				start = i
			}
			continue
		}
		if start < 0 {
			continue
		}
		if token := strings.TrimRight(text[start:i], "."); token != "" {
			fn(token, text[:start], text[start+len(token):])
		}
		start = -1
	}
}

func hostPosition(before, after string) bool {
	for _, p := range []string{"//", "@", "host ", "lookup ", `host "`, `host '`} {
		if strings.HasSuffix(before, p) {
			return true
		}
	}
	return len(after) > 1 && after[0] == ':' && after[1] >= '0' && after[1] <= '9'
}
