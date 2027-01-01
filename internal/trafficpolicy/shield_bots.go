package trafficpolicy

import (
	_ "embed"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
)

//go:embed shield_bots.txt
var shippedBotList string

// ParseBotList reads one substring per line, skipping blanks and # comments.
func ParseBotList(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// DefaultBotAgents returns the shipped denylist.
func DefaultBotAgents() []string { return ParseBotList(shippedBotList) }

// savedBotAgents is the list saved in the settings; nil means none is saved.
var savedBotAgents atomic.Pointer[[]string]

// PublishBotAgents makes list the base denylist of every matcher at once; an empty list restores the file or shipped one.
func PublishBotAgents(list []string) {
	clean := NewBotMatcherFrom(list).patterns
	if len(clean) == 0 {
		savedBotAgents.Store(nil)
		return
	}
	savedBotAgents.Store(&clean)
}

// PublishedBotAgents is the saved denylist in force, nil when none is saved.
func PublishedBotAgents() []string {
	if saved := savedBotAgents.Load(); saved != nil {
		return slices.Clone(*saved)
	}
	return nil
}

// BotAgentsSaved reports whether a saved list is in force.
func BotAgentsSaved() bool { return savedBotAgents.Load() != nil }

// BotMatcher matches user agents against lower-case substrings.
type BotMatcher struct {
	patterns []string
	// extra is set when patterns is only the fallback base, which a saved list replaces.
	extra []string
	live  bool
}

// BotAgentsFor returns the saved denylist, else the file named by
// l.ShieldBotListFile when set, else the shipped one.
func BotAgentsFor(l Limits) ([]string, error) {
	if saved := savedBotAgents.Load(); saved != nil {
		return slices.Clone(*saved), nil
	}
	return fallbackBotAgents(l)
}

func fallbackBotAgents(l Limits) ([]string, error) {
	if l.ShieldBotListFile == "" {
		return DefaultBotAgents(), nil
	}
	data, err := os.ReadFile(l.ShieldBotListFile)
	if err != nil {
		return nil, fmt.Errorf("trafficpolicy: read bot list: %w", err)
	}
	return ParseBotList(string(data)), nil
}

// FallbackBotAgents is the denylist in force while none is saved.
func FallbackBotAgents(l Limits) []string {
	list, err := fallbackBotAgents(l)
	if err != nil {
		return DefaultBotAgents()
	}
	return list
}

// NewBotMatcher builds a matcher over BotAgentsFor plus extra per-domain entries.
func NewBotMatcher(l Limits, extra []string) (*BotMatcher, error) {
	base, err := fallbackBotAgents(l)
	if err != nil {
		if !BotAgentsSaved() {
			return nil, err
		}
		base = DefaultBotAgents()
	}
	return &BotMatcher{patterns: base, extra: NewBotMatcherFrom(extra).patterns, live: true}, nil
}

// NewBotMatcherFrom builds a matcher over exactly patterns.
func NewBotMatcherFrom(patterns []string) *BotMatcher {
	out := make([]string, 0, len(patterns))
	for _, p := range patterns {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" {
			out = append(out, p)
		}
	}
	return &BotMatcher{patterns: out}
}

// Match reports whether userAgent contains a denylisted substring.
func (m *BotMatcher) Match(userAgent string) bool {
	if m == nil || userAgent == "" {
		return false
	}
	ua := strings.ToLower(userAgent)
	base := m.patterns
	if m.live {
		if saved := savedBotAgents.Load(); saved != nil {
			base = *saved
		}
	}
	contained := func(p string) bool { return strings.Contains(ua, p) }
	return slices.ContainsFunc(base, contained) || slices.ContainsFunc(m.extra, contained)
}
