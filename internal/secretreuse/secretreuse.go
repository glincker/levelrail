// Package secretreuse finds secrets that hold the same value. Values are only
// compared under a random key that lives as long as one Grouper, so nothing a
// caller sees or stores can be used to test a guess.
package secretreuse

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

const (
	idPrefix  = "reuse_"
	idHexSize = 24
)

// Member is one place a value is stored: an app's secret, or a shared secret
// when Scope is set.
type Member struct {
	App   string
	Scope string
	Key   string
}

func (m Member) name() string { return m.App + "\x00" + m.Scope + "\x00" + m.Key }

// commonValues are defaults many unrelated apps hold on purpose or by accident.
// An equal copy of one says nothing about a shared credential.
var commonValues = map[string]bool{
	"administrator": true, "changeme": true, "changemenow": true, "change-me": true, "change_me": true,
	"development": true, "disabled": true, "enabled": true, "localhost": true, "mysecretpassword": true,
	"password": true, "password123": true, "placeholder": true, "postgres": true, "postgresql": true,
	"production": true, "replace-me": true, "replaceme": true, "secret": true, "supersecret": true,
	"your-secret-here": true, "0123456789": true, "1234567890": true, "123456789012": true,
}

// Comparable reports whether value is specific enough that two equal copies
// mean one credential. Short, well known and repeated-character values are not.
func Comparable(value string, minLength int) bool {
	// ref: 25e8c4645fcb
	v := strings.TrimSpace(value)
	if v == "" || len(v) < minLength || commonValues[strings.ToLower(v)] {
		return false
	}
	return strings.Trim(v, v[:1]) != ""
}

// Grouper collects members by value. It keeps keyed marks, never the values.
type Grouper struct {
	key       []byte
	minLength int
	byMark    map[string][]Member
}

// New returns a Grouper with its own random key.
func New(minLength int) (*Grouper, error) {
	key := make([]byte, sha256.Size)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("secretreuse: random key: %w", err)
	}
	return &Grouper{key: key, minLength: minLength, byMark: map[string][]Member{}}, nil
}

// Add records where value is stored and reports whether it is compared at all.
func (g *Grouper) Add(m Member, value string) bool {
	if !Comparable(value, g.minLength) {
		return false
	}
	mac := hmac.New(sha256.New, g.key)
	mac.Write([]byte(value))
	mark := string(mac.Sum(nil))
	g.byMark[mark] = append(g.byMark[mark], m)
	return true
}

// Groups returns every value held by two or more apps, or by one app and a
// shared secret of the same name, which is what a half finished move leaves.
func (g *Grouper) Groups() [][]Member {
	out := [][]Member{}
	for _, members := range g.byMark {
		if !reused(members) {
			continue
		}
		slices.SortFunc(members, func(a, b Member) int { return strings.Compare(a.name(), b.name()) })
		out = append(out, members)
	}
	slices.SortFunc(out, func(a, b []Member) int { return strings.Compare(a[0].name(), b[0].name()) })
	return out
}

func reused(members []Member) bool {
	apps, shared := map[string]bool{}, map[string]bool{}
	for _, m := range members {
		if m.Scope != "" {
			shared[m.Key] = true
		} else {
			apps[m.App] = true
		}
	}
	if len(apps) > 1 {
		return true
	}
	return slices.ContainsFunc(members, func(m Member) bool { return m.Scope == "" && shared[m.Key] })
}

// ID names a group by its members only. It must never depend on the value.
func ID(members []Member) string {
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, m.name())
	}
	slices.Sort(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\x01")))
	return idPrefix + hex.EncodeToString(sum[:])[:idHexSize]
}
