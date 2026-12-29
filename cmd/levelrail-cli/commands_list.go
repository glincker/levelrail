package main

import (
	"io"
	"regexp"
	"strings"
)

// commandEntry is one command in "commands --json", read by agents and completion.
type commandEntry struct {
	Command string `json:"command"`
	Summary string `json:"summary"`
	Usage   string `json:"usage"`
}

// usageGapRe separates a usage line from the description column beside it.
var usageGapRe = regexp.MustCompile(`\s{2,}`)

// runCommandsList implements "commands --json".
func runCommandsList(prog string, stdout, stderr io.Writer) int {
	// ref: 0b0eb97f4aa2
	if err := writeJSONValue(stdout, listCommands(prog, collectDocsOpt(true))); err != nil {
		return reportError(stdout, stderr, true, err)
	}
	return exitOK
}

// listCommands flattens the docs nodes, adding the leaf verbs that have no node of their own.
func listCommands(prog string, nodes []docsNode) []commandEntry {
	seen := map[string]bool{}
	for _, n := range nodes {
		seen[strings.Join(n.Path, " ")] = true
	}
	var out []commandEntry
	for _, n := range nodes {
		path := strings.Join(n.Path, " ")
		out = append(out, commandFromHelp(prog, path, n.Help, helpSummary(n.Help)))
		for _, c := range n.Children {
			if child := path + " " + c; !seen[child] {
				seen[child] = true
				out = append(out, commandFromHelp(prog, child, n.Help, ""))
			}
		}
	}
	return out
}

// commandFromHelp takes the usage line, and its side description when there is one, from help text.
func commandFromHelp(prog, path, help, fallback string) commandEntry {
	e := commandEntry{Command: path, Summary: fallback, Usage: prog + " " + path}
	prefix := canonicalProg + " " + path
	for _, line := range strings.Split(help, "\n") {
		line = strings.TrimSpace(line)
		if line != prefix && !strings.HasPrefix(line, prefix+" ") {
			continue
		}
		parts := usageGapRe.Split(line, 2)
		e.Usage = prog + strings.TrimPrefix(parts[0], canonicalProg)
		if len(parts) == 2 {
			e.Summary = parts[1]
		}
		break
	}
	return e
}

// helpSummary is the first prose line of a help text: not a heading, not indented.
func helpSummary(help string) string {
	for _, line := range strings.Split(help, "\n") {
		if line == "" || strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || strings.HasSuffix(line, ":") || strings.HasPrefix(line, "Usage") {
			continue
		}
		return strings.TrimSpace(line)
	}
	return ""
}
