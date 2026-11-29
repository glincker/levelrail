// Package previewnames builds automatic preview host labels (ADR 090). It is pure: no I/O and no store access.
package previewnames

import (
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// MaxLabelLen is the DNS limit for one label.
const MaxLabelLen = 63

// Style picks how a preview label is formed.
type Style string

// Supported styles. pr is the default and matches the label used today.
const (
	StylePR       Style = "pr"
	StyleBranch   Style = "branch"
	StyleReadable Style = "readable"
	// StyleBranchDeploy is for branch deploys only and keeps the -br- infix of the deploy app name.
	StyleBranchDeploy Style = "branch-deploy"
)

// Input describes one preview.
type Input struct {
	App    string
	Number int
	Branch string
	Style  Style
}

// Policy carries the live settings. Reserved lists labels a preview may not take.
type Policy struct {
	Reserved       []string
	DashboardLabel string
	MaxAttempts    int
}

// NoFreeNameError reports that every candidate label was taken.
type NoFreeNameError struct {
	Base     string
	Attempts int
}

func (e *NoFreeNameError) Error() string {
	return fmt.Sprintf("no free preview name: %q and %d numbered variants are all taken", e.Base, e.Attempts)
}

// DefaultReserved mirrors the previews.domain_reserved_labels default.
func DefaultReserved() []string {
	return []string{"www", "api", "mail", "admin", "dashboard", "app", "status"}
}

// Slug lowercases s and turns runs of other characters into one hyphen.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	return b.String()
}

var prLike = regexp.MustCompile(`^pr-[0-9]+$`)

var hashEnc = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hashEnc.EncodeToString(sum[:])[:4]
}

// fit joins app and suffix within the label limit. The suffix (pull request or branch part) is kept
// whole while the app part is cut, and a hash of the full name keeps long names apart.
func fit(app, suffix string) string {
	full := app + suffix
	if len(full) <= MaxLabelLen {
		return full
	}
	h := shortHash(full)
	keep := MaxLabelLen - len(suffix) - len(h) - 1
	if keep < 1 {
		// Suffix alone is too long, so cut the whole name instead.
		keep = MaxLabelLen - len(h) - 1
		return strings.TrimRight(full[:keep], "-") + "-" + h
	}
	return strings.TrimRight(app[:keep], "-") + "-" + h + suffix
}

// Label returns the base label for a preview, at most 63 characters, with no reserved or collision handling.
func Label(in Input) string {
	app := Slug(in.App)
	if app == "" {
		app = "app"
	}
	prSuffix := "-pr-" + strconv.Itoa(in.Number)
	switch in.Style {
	case StyleBranchDeploy:
		if b := Slug(in.Branch); b != "" {
			return fit(app, "-br-"+b)
		}
	case StyleBranch:
		if b := Slug(in.Branch); b != "" {
			// A branch named pr-<n> must never equal the label of pull request n.
			if prLike.MatchString(b) {
				b += "-b"
			}
			return fit(app, "-"+b)
		}
	case StyleReadable:
		return fit(app, readableSuffix(in.App, in.Number))
	}
	return fit(app, prSuffix)
}

func readableSuffix(app string, n int) string {
	sum := sha256.Sum256([]byte(Slug(app) + "|" + strconv.Itoa(n)))
	adj := readableAdjectives[(int(sum[0])<<8|int(sum[1]))%len(readableAdjectives)]
	noun := readableNouns[(int(sum[2])<<8|int(sum[3]))%len(readableNouns)]
	return "-" + adj + "-" + noun
}

func (p Policy) isReserved(label string) bool {
	l := strings.ToLower(label)
	if l == "" {
		return false
	}
	if l == strings.ToLower(p.DashboardLabel) {
		return true
	}
	for _, r := range p.Reserved {
		if l == strings.ToLower(strings.TrimSpace(r)) {
			return true
		}
	}
	return false
}

// avoidReserved suffixes a reserved label with -preview, repeating when the result is reserved too.
func (p Policy) avoidReserved(label string) string {
	l := strings.ToLower(label)
	for i := 0; i < 3 && p.isReserved(l); i++ {
		l = trimTo(l, len("-preview")) + "-preview"
	}
	return l
}

// trimTo cuts s so that room more characters still fit in a label. A cut label ends in a hash of the
// whole name, so the cut never leaves a tail that reads like another pull request number.
func trimTo(s string, room int) string {
	if len(s)+room <= MaxLabelLen {
		return s
	}
	keep := MaxLabelLen - room - 5
	return strings.TrimRight(s[:keep], "-") + "-" + shortHash(s)
}

// Assign picks a free label: the base label, then -2, -3 and so on, up to MaxAttempts numbered tries.
// taken reports labels already owned by an app or a preview. Provider zone records are not checked here.
func Assign(in Input, p Policy, taken func(label string) bool) (string, error) {
	base := p.avoidReserved(Label(in))
	if !taken(base) {
		return base, nil
	}
	for n := 2; n <= p.MaxAttempts+1; n++ {
		suffix := "-" + strconv.Itoa(n)
		cand := trimTo(base, len(suffix)) + suffix
		if !p.isReserved(cand) && !taken(cand) {
			return cand, nil
		}
	}
	return "", &NoFreeNameError{Base: base, Attempts: p.MaxAttempts}
}

// Resolve keeps a stored label across pushes, even when the style setting changed, and assigns one on first use.
func Resolve(stored string, in Input, p Policy, taken func(label string) bool) (string, error) {
	if s := strings.TrimSpace(stored); s != "" {
		return s, nil
	}
	return Assign(in, p, taken)
}

// Host joins a label and the preview domain, or returns empty when the feature is off.
func Host(label, domain string) string {
	d := strings.Trim(strings.ToLower(strings.TrimSpace(domain)), ".")
	if d == "" || label == "" {
		return ""
	}
	return label + "." + d
}
