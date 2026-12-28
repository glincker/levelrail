package search

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// One query runs a few fetches (words, parsed object, typo), each cached on its own.
const candCacheSize = 128

// maxCachedRows keeps the large later pages of a narrowly scoped caller out of the cache.
const maxCachedRows = 2000

// candCache holds raw (pre-authorization) candidate lists per query for one
// index generation. Authorization still runs per request on the cached rows.
type candCache struct {
	mu      sync.Mutex
	gen     uint64
	entries map[string][]candidate
	order   []string
}

func candKey(q Query, kind Kind, mode matchMode, offset, size int) string {
	return strings.Join([]string{strings.Join(q.Text, "\x00"), q.App, q.Env, q.Tag, q.Node, string(kind), string(q.verb), q.status,
		fmt.Sprint(q.since.Unix(), q.until.Unix(), mode, offset, size)}, "\x01")
}

func (c *candCache) get(gen uint64, key string) ([]candidate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen {
		return nil, false
	}
	v, ok := c.entries[key]
	return v, ok
}

func (c *candCache) put(gen uint64, key string, v []candidate) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen || c.entries == nil {
		c.gen, c.entries, c.order = gen, map[string][]candidate{}, nil
	}
	if _, ok := c.entries[key]; !ok {
		if len(c.order) >= candCacheSize {
			delete(c.entries, c.order[0])
			c.order = c.order[1:]
		}
		c.order = append(c.order, key)
	}
	c.entries[key] = v
}

// fetch is one cached index page. The generation is read before the query, so a
// reconcile that lands mid-query leaves the result under the old generation.
func (s *Service) fetch(ctx context.Context, q Query, kind Kind, mode matchMode, offset, size int) ([]candidate, error) {
	gen := s.indexGen.Load()
	key := candKey(q, kind, mode, offset, size)
	if v, ok := s.cache.get(gen, key); ok {
		return v, nil
	}
	cands, err := fetchCandidates(ctx, s.db, q, kind, mode, offset, size)
	if err != nil {
		return nil, err
	}
	if len(cands) <= maxCachedRows {
		s.cache.put(gen, key, cands)
	}
	return cands, nil
}

// fetchAllowed returns the best limit rows that pass allowed. It pages past refused rows,
// so other tenants' matches never push out the caller's own.
func (s *Service) fetchAllowed(ctx context.Context, q Query, kind Kind, mode matchMode, limit int, allowed func(Doc) bool) ([]candidate, error) {
	var out []candidate
	// A reconcile between two pages can shift rows, so a ref may come back twice.
	seen := map[string]bool{}
	for offset, size := 0, candidateLimit; ; offset, size = offset+size, size*2 {
		page, err := s.fetch(ctx, q, kind, mode, offset, size)
		if err != nil {
			return nil, err
		}
		for _, cd := range page {
			if seen[cd.doc.Ref] || cd.loose && !sharesEnoughTrigrams(q.Text, cd.doc) || !allowed(cd.doc) {
				continue
			}
			seen[cd.doc.Ref] = true
			if out = append(out, cd); len(out) == limit {
				return out, nil
			}
		}
		if len(page) < size {
			return out, nil
		}
	}
}

type fetchStep struct {
	q    Query
	kind Kind
	mode matchMode
}

// candidates returns the first non-empty reading of the query: the typed words, then
// what the parse says was meant, then near misses. A reading whose rows are all refused
// counts as empty, so a hidden name answers exactly like an unknown one.
func (s *Service) candidates(ctx context.Context, q Query, p Parsed, kind Kind, allowed func(Doc) bool) ([]candidate, error) {
	for _, st := range fetchSteps(q, p, kind) {
		cands, err := s.fetchAllowed(ctx, st.q, st.kind, st.mode, candidateLimit, allowed)
		if err != nil || len(cands) > 0 {
			return cands, err
		}
	}
	return nil, nil
}

func fetchSteps(q Query, p Parsed, kind Kind) []fetchStep {
	q.verb = p.Verb
	steps := []fetchStep{{q, kind, matchStrict}}
	typos := q
	if p.understood() {
		meant := q
		meant.Text = p.Terms
		if host := p.Args["domain"]; len(p.Terms) == 0 && host != "" && p.Verb != VerbAdd {
			meant.Text = []string{host}
		}
		typos = meant
		mk := kind
		if mk == "" && (p.Verb == "" || p.Verb == VerbShow || p.asksDeployments()) {
			mk = p.ObjectKind
			if p.asksDeployments() {
				mk = KindDeployment
			}
		}
		if mk == KindDeployment {
			meant.status, meant.since, meant.until = deploymentStatus(p.State), p.Since, p.Until
		}
		if len(meant.Text) > 0 || mk != "" && mk != kind || meant.status != "" || !meant.since.IsZero() {
			steps = append(steps, fetchStep{meant, mk, matchStrict})
			// Nothing in that state: the named thing itself is still the best answer.
			if len(meant.Text) > 0 && mk != kind {
				steps = append(steps, fetchStep{typos, kind, matchStrict})
			}
		}
		// "why is my site down" names nothing: offer the verb on everything it applies to.
		if len(meant.Text) == 0 && p.Verb != "" && (kind == "" || kind == KindAction) {
			offer := q
			offer.Text = []string{string(p.Verb)}
			steps = append(steps, fetchStep{offer, KindAction, matchStrict})
		}
	}
	if slices.ContainsFunc(typos.Text, typoable) {
		steps = append(steps, fetchStep{typos, kind, matchLoose})
	}
	return steps
}
