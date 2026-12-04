package trafficclass

import (
	_ "embed"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed bots.txt
var botTokens string

//go:embed monitors.txt
var monitorTokens string

// maxBotAgent bounds how much of the User-Agent is scanned, matching what the access ring keeps.
const maxBotAgent = 160

// automaton is an Aho-Corasick matcher over lowercase tokens. Matching folds
// ASCII case on the fly, so scanning a User-Agent allocates nothing.
type automaton struct {
	root  [256]int32
	edges [][]edge
	fail  []int32
	// name is the token index that ends at, or is a suffix of, each state; -1 when none.
	name   []int32
	tokens []string
}

type edge struct {
	b  byte
	to int32
}

func newAutomaton(tokens []string) *automaton {
	a := &automaton{tokens: tokens, edges: [][]edge{nil}, fail: []int32{0}, name: []int32{-1}}
	for i, tok := range tokens {
		s := int32(0)
		for j := 0; j < len(tok); j++ {
			b := tok[j]
			next := a.step(s, b)
			if next < 0 {
				next = int32(len(a.edges)) //nolint:gosec // bounded by the embedded token list
				a.edges = append(a.edges, nil)
				a.fail = append(a.fail, 0)
				a.name = append(a.name, -1)
				if s == 0 {
					a.root[b] = next
				} else {
					a.edges[s] = append(a.edges[s], edge{b, next})
				}
			}
			s = next
		}
		if a.name[s] < 0 {
			a.name[s] = int32(i)
		}
	}
	a.link()
	return a
}

// step follows an existing trie edge, or returns -1.
func (a *automaton) step(s int32, b byte) int32 {
	if s == 0 {
		if t := a.root[b]; t != 0 {
			return t
		}
		return -1
	}
	for _, e := range a.edges[s] {
		if e.b == b {
			return e.to
		}
	}
	return -1
}

// link computes failure links breadth first and carries the first token name down each chain.
func (a *automaton) link() {
	var queue []int32
	for b := 0; b < 256; b++ {
		if t := a.root[b]; t != 0 {
			queue = append(queue, t)
		}
	}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		for _, e := range a.edges[s] {
			f := a.fail[s]
			for {
				if t := a.step(f, e.b); t >= 0 {
					a.fail[e.to] = t
					break
				}
				if f == 0 {
					break
				}
				f = a.fail[f]
			}
			if a.name[e.to] < 0 {
				a.name[e.to] = a.name[a.fail[e.to]]
			}
			queue = append(queue, e.to)
		}
	}
}

// find returns the first token found in s, ignoring ASCII case.
func (a *automaton) find(s string) (string, bool) {
	state := int32(0)
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		for {
			if t := a.step(state, b); t >= 0 {
				state = t
				break
			}
			if state == 0 {
				break
			}
			state = a.fail[state]
		}
		if n := a.name[state]; n >= 0 {
			return a.tokens[n], true
		}
	}
	return "", false
}

var (
	botMatcher     = newAutomaton(parseTokens(botTokens))
	monitorMatcher = newAutomaton(parseTokens(monitorTokens))
)

// monitorName reports whether the User-Agent belongs to an uptime or health monitor.
func monitorName(ua string) (string, bool) {
	if len(ua) > maxBotAgent {
		ua = ua[:maxBotAgent]
	}
	return monitorMatcher.find(ua)
}

func parseTokens(raw string) []string {
	var out []string
	for _, line := range strings.Split(raw, "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// extraBots is the operator-supplied matcher, rebuilt when the source list changes.
type extraBots struct {
	until time.Time
	key   string
	match *automaton
}

var (
	extraSource atomic.Pointer[func() []string]
	extraState  atomic.Pointer[extraBots]
)

// SetExtraBotSource makes the classifier also match the operator's own patterns. No network is used.
func SetExtraBotSource(fn func() []string) {
	extraSource.Store(&fn)
	extraState.Store(nil)
}

// extraRefresh is how long a read of the source is reused, so the hot path stays a pointer load.
func extraRefresh() time.Duration {
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv("APP_VISITOR_BOT_PATTERNS_REFRESH"))); err == nil && d > 0 {
		return d
	}
	return 30 * time.Second
}

func extraMatcher() *automaton {
	src := extraSource.Load()
	if src == nil {
		return nil
	}
	cur := extraState.Load()
	now := time.Now()
	if cur != nil && now.Before(cur.until) {
		return cur.match
	}
	toks := parseTokens(strings.Join((*src)(), "\n"))
	key := strings.Join(toks, "\n")
	// The interval is read only on rebuild: parsing it per request allocates.
	next := &extraBots{until: now.Add(extraRefresh()), key: key}
	if cur != nil && cur.key == key {
		next.match = cur.match
	} else if len(toks) > 0 {
		next.match = newAutomaton(toks)
	}
	extraState.Store(next)
	return next.match
}

// botName reports whether the client is automated: the shield turned it away,
// it sent no User-Agent, it is a headless browser, or it matches a known token.
func botName(ua string, shielded bool) (string, bool) {
	if len(ua) > maxBotAgent {
		ua = ua[:maxBotAgent]
	}
	if ua == "" {
		return UnknownBot, true
	}
	if name, ok := botMatcher.find(ua); ok {
		return name, true
	}
	if m := extraMatcher(); m != nil {
		if name, ok := m.find(ua); ok {
			return name, true
		}
	}
	if shielded {
		return UnknownBot, true
	}
	return "", false
}
