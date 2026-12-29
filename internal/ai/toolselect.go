package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/mcptools"
	"github.com/glincker/levelrail/internal/store"
)

// findToolsName is the engine's own tool for loading more of the catalog.
const findToolsName = "find_tools"

var findToolsSpec = ToolSpec{
	Name: findToolsName,
	Description: "Only part of the platform's tools are listed. If none fits the task, call this with a few words " +
		"about what you need (or an exact tool name) and the matching tools are listed from the next step.",
	InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"}},"required":["query"]}`),
	Traits:      ToolTraits{Known: true, ReadOnly: true},
}

// selectingTools adds find_tools to a catalog too large to send whole.
// Hiding a tool is not a permission: every call still passes the usual gates.
type selectingTools struct {
	ToolExecutor
	max int
}

func (s selectingTools) ListTools(ctx context.Context) ([]ToolSpec, error) {
	// ref: 0210aeb87769
	all, err := s.ToolExecutor.ListTools(ctx)
	if err != nil || !selectionActive(all, s.max) {
		return all, err
	}
	return append(slices.Clip(all), findToolsSpec), nil
}

func (s selectingTools) Call(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if name != findToolsName || s.max <= 0 {
		return s.ToolExecutor.Call(ctx, name, args)
	}
	all, err := s.ToolExecutor.ListTools(ctx)
	if err != nil {
		return "", false, fmt.Errorf("ai: find tools: %w", err)
	}
	if names := matchTools(all, findQuery(args), s.max); len(names) > 0 {
		return "Now listed, call them directly: " + strings.Join(names, ", "), false, nil
	}
	names := make([]string, len(all))
	for i, t := range all {
		names[i] = t.Name
	}
	return "Nothing matched. Call find_tools again with an exact name from: " + strings.Join(names, ", "), false, nil
}

func selectionActive(all []ToolSpec, limit int) bool {
	return limit > 0 && len(all) > limit
}

func findQuery(args json.RawMessage) string {
	var in struct {
		Query string `json:"query"`
	}
	_ = json.Unmarshal(args, &in)
	return in.Query
}

// selectTools returns the specs to send this step: the core set, matches for
// every operator message and find_tools query, and tools already called.
// It depends only on its arguments, so a resumed turn selects the same set.
func selectTools(all []ToolSpec, rows []store.AIChatMessage, limit int) []ToolSpec {
	// all includes find_tools only when the catalog exceeded the limit.
	if limit <= 0 || !slices.ContainsFunc(all, func(t ToolSpec) bool { return t.Name == findToolsName }) {
		return all
	}
	keep := map[string]bool{findToolsName: true}
	for _, name := range mcptools.DynamicCoreTools() {
		keep[name] = true
	}
	add := func(query string) {
		for _, name := range matchTools(all, query, limit) {
			keep[name] = true
		}
	}
	for _, row := range rows {
		if row.Role == store.AIChatRoleUser {
			add(row.Content)
		}
		for _, tc := range row.ToolCalls {
			keep[tc.Name] = true
			if tc.Name == findToolsName {
				add(findQuery(tc.Arguments))
			}
		}
	}
	out := make([]ToolSpec, 0, len(keep))
	for _, t := range all {
		if keep[t.Name] {
			out = append(out, t)
		}
	}
	return out
}

// matchTools names the tools written out in query, then up to limit more
// ranked by shared words, where rarer words and name hits weigh more.
func matchTools(all []ToolSpec, query string, limit int) []string {
	const scale, nameWeight = 1000, 3
	words := toolWords(query)
	mentioned := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		mentioned[f] = true
	}

	inName := make([]map[string]bool, len(all))
	inDesc := make([]map[string]bool, len(all))
	df := map[string]int{}
	for i, t := range all {
		inName[i], inDesc[i] = toolWords(t.Name), toolWords(t.Description)
		for w := range words {
			if inName[i][w] || inDesc[i][w] {
				df[w]++
			}
		}
	}

	type hit struct {
		name  string
		score int
	}
	var exact []string
	var hits []hit
	for i, t := range all {
		if t.Name == findToolsName {
			continue
		}
		if mentioned[t.Name] {
			exact = append(exact, t.Name)
			continue
		}
		score := 0
		for w := range words {
			switch {
			case inName[i][w]:
				score += nameWeight * scale / df[w]
			case inDesc[i][w]:
				score += scale / df[w]
			}
		}
		if score > 0 {
			hits = append(hits, hit{t.Name, score})
		}
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(a.name, b.name)
	})
	for _, h := range hits[:min(limit, len(hits))] {
		exact = append(exact, h.name)
	}
	return exact
}

var toolStopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "what": true, "why": true, "how": true,
	"can": true, "you": true, "please": true, "this": true, "that": true, "from": true, "are": true,
}

// toolWords splits text into lower case words with a plural "s" removed.
func toolWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len(f) < 3 || toolStopWords[f] {
			continue
		}
		if len(f) > 3 {
			f = strings.TrimSuffix(f, "s")
		}
		out[f] = true
	}
	return out
}
