package search

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// AlternativeType says why another search is offered.
type AlternativeType string

// Alternative types.
const (
	// AlternativeClosest replaces a word with the nearest visible name.
	AlternativeClosest AlternativeType = "closest"
	// AlternativeFewerWords drops the word that stopped the match.
	AlternativeFewerWords AlternativeType = "fewer_words"
	// AlternativeLogs sends error text to log search.
	AlternativeLogs AlternativeType = "logs"
)

// Alternative is one way out of a query that matched nothing.
type Alternative struct {
	Type  AlternativeType `json:"type"`
	Query string          `json:"query"`
}

const (
	maxClosest = 3
	// maxDropWords bounds the extra searches one empty query can cause.
	maxDropWords = 6
	// maxClosestTries caps the rewrites searched, hit or not.
	maxClosestTries = 8
)

var nameKinds = []Kind{KindApp, KindDatabase, KindStaticSite, KindDomain, KindScheduledTask, KindPipeline, KindMonitor, KindNode, KindProject, KindEnv, KindTemplate}

var errorTextRe = regexp.MustCompile(`(?i)\b(errors?|exception|panic|fatal|traceback|segfault|refused|timeout|timed out|unhandled|denied|oomkilled|econn[a-z]+|exit (code|status) [1-9]\d*|50[0-4])\b`)

// alternatives builds the offers for an empty result. Names come only from docs the caller
// may see and every rewritten query is run as the caller, so a hidden name changes nothing.
func (s *Service) alternatives(ctx context.Context, c Caller, req Request) ([]Alternative, error) {
	// ref: f08f4a1de7f8
	words := strings.Fields(req.Q)
	lex := lexiconFor(req.Locale)
	var free []int
	for i, w := range words {
		if _, _, scoped := cutScope(w); !scoped && !lex.stop[strings.ToLower(w)] {
			free = append(free, i)
		}
	}
	finds := func(q string) (bool, error) {
		r := req
		r.Q = q
		p, _ := s.parse(r)
		hits, _, err := s.ranked(ctx, c, r, p)
		return len(hits) > 0, err
	}
	out, err := s.closest(ctx, c, req, words, free, finds)
	if err != nil {
		return nil, err
	}
	shorter, err := fewerWords(words, free, finds)
	if err != nil {
		return nil, err
	}
	if shorter != "" && !slices.ContainsFunc(out, func(a Alternative) bool { return a.Query == shorter }) {
		out = append(out, Alternative{AlternativeFewerWords, shorter})
	}
	if errorTextRe.MatchString(req.Q) {
		// Log search reads only what the caller's apps and databases wrote.
		for _, k := range []Kind{KindApp, KindDatabase} {
			seen, err := s.fetchAllowed(ctx, Query{}, k, matchStrict, 1, c.sees)
			if err != nil {
				return nil, err
			}
			if len(seen) > 0 {
				out = append(out, Alternative{AlternativeLogs, strings.TrimSpace(req.Q)})
				break
			}
		}
	}
	return out, nil
}

// closest rewrites one mistyped word to a near name.
func (s *Service) closest(ctx context.Context, c Caller, req Request, words []string, free []int, finds func(string) (bool, error)) ([]Alternative, error) {
	lex := lexiconFor(req.Locale)
	var typed []int
	for _, i := range free {
		w := strings.ToLower(words[i])
		_, verb := lex.Verbs[w]
		_, kind := lex.Kinds[w]
		_, state := lex.States[w]
		if !verb && !kind && !state && utf8.RuneCountInString(w) >= 3 && !hasCJK(w) {
			typed = append(typed, i)
		}
	}
	if len(typed) == 0 || len(typed) > maxDropWords {
		return nil, nil
	}
	var names []string
	for _, k := range nameKinds {
		cands, err := s.fetchAllowed(ctx, Query{}, k, matchStrict, candidateLimit, c.sees)
		if err != nil {
			return nil, err
		}
		for _, cd := range cands {
			names = append(names, cd.doc.Title)
		}
	}
	type near struct {
		query    string
		distance int
	}
	var found []near
	for _, i := range typed {
		for _, name := range names {
			d, ok := closeDistance(strings.ToLower(words[i]), strings.ToLower(name))
			if !ok {
				continue
			}
			next := slices.Clone(words)
			next[i] = name
			found = append(found, near{strings.Join(next, " "), d})
		}
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].distance != found[j].distance {
			return found[i].distance < found[j].distance
		}
		return found[i].query < found[j].query
	})
	var out []Alternative
	tries := 0
	for i, n := range found {
		if len(out) == maxClosest || tries == maxClosestTries {
			break
		}
		if i > 0 && found[i-1].query == n.query {
			continue
		}
		tries++
		ok, err := finds(n.query)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, Alternative{AlternativeClosest, n.query})
		}
	}
	return out, nil
}

// fewerWords drops the weakest word: one that finds nothing alone, else the shortest.
func fewerWords(words []string, free []int, finds func(string) (bool, error)) (string, error) {
	if len(free) < 2 || len(free) > maxDropWords {
		return "", nil
	}
	alone := map[int]bool{}
	for _, i := range free {
		ok, err := finds(words[i])
		if err != nil {
			return "", err
		}
		alone[i] = ok
	}
	order := slices.Clone(free)
	sort.SliceStable(order, func(a, b int) bool {
		i, j := order[a], order[b]
		if alone[i] != alone[j] {
			return !alone[i]
		}
		return utf8.RuneCountInString(words[i]) < utf8.RuneCountInString(words[j])
	})
	for _, i := range order {
		q := strings.Join(slices.Delete(slices.Clone(words), i, i+1), " ")
		ok, err := finds(q)
		if err != nil || ok {
			return q, err
		}
	}
	return "", nil
}
