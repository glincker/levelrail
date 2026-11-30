package main

import (
	"embed"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/clitree"
)

//go:embed docs_topics/*.txt
var docsTopicFS embed.FS

// docsTopicOrder is the reading order "docs topics" prints; a test keeps it in step with the files.
var docsTopicOrder = []string{"getting-started", "deploy", "domains", "env", "auth", "doctor", "update", "troubleshooting"}

type docsTopicEntry struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
	Text    string `json:"text,omitempty"`
}

func docsTopic(prog, name string) (string, bool) {
	b, err := docsTopicFS.ReadFile("docs_topics/" + name + ".txt")
	if err != nil {
		return "", false
	}
	return strings.ReplaceAll(string(b), "{prog}", prog), true
}

func docsTopicSummary(text string) string {
	first, _, _ := strings.Cut(text, "\n")
	return first
}

// runDocsTopic prints one topic, or the list for "topics"; both work offline from text embedded in the binary.
func runDocsTopic(prog, name string, jsonOut bool, stdout, stderr io.Writer) int {
	if name == "topics" {
		entries := make([]docsTopicEntry, 0, len(docsTopicOrder))
		for _, n := range docsTopicOrder {
			text, _ := docsTopic(prog, n)
			entries = append(entries, docsTopicEntry{Name: n, Summary: docsTopicSummary(text)})
		}
		if jsonOut {
			return writeDocsJSON(stdout, stderr, entries)
		}
		for _, e := range entries {
			_, _ = fmt.Fprintf(stdout, "  %-16s %s\n", e.Name, e.Summary)
		}
		_, _ = fmt.Fprintf(stdout, "\nRun \"%s docs <topic>\" to read one.\n", prog)
		return exitOK
	}
	text, ok := docsTopic(prog, name)
	if !ok {
		return reportError(stdout, stderr, jsonOut, withGuidance(newValidationError("no docs topic %q", name), "topics are "+strings.Join(docsTopicOrder, ", "), prog+" docs topics"))
	}
	if jsonOut {
		return writeDocsJSON(stdout, stderr, docsTopicEntry{Name: name, Summary: docsTopicSummary(text), Text: text})
	}
	_, _ = fmt.Fprint(stdout, text)
	return exitOK
}

func writeDocsJSON(stdout, stderr io.Writer, v any) int {
	if err := writeJSONValue(stdout, v); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// docsOverviewPage is lrail.1: the main commands from the simple usage, the topics, then every group page.
func docsOverviewPage(groupPages []string) string {
	const prog = "levelrail-cli"
	var b strings.Builder
	b.WriteString(".TH LRAIL 1 \"\" \"levelrail-cli\"\n.SH NAME\nlrail, levelrail-cli \\- deploy and run apps on your servers\n")
	b.WriteString(".SH SYNOPSIS\n.B lrail\n.I command\n[options]\n")
	b.WriteString(".SH DESCRIPTION\nlrail is the short name of levelrail-cli. Every command takes \\-h for its flags, and \\fBlevelrail-cli help advanced\\fR lists the other commands.\n")
	b.WriteString(".SH COMMANDS\n")
	for _, v := range clitree.SimpleVerbs() {
		usage, desc, _ := strings.Cut(simpleVerbHelp[v], "   ")
		fmt.Fprintf(&b, ".TP\n.B %s\n%s\n", roffText(prog+" "+strings.TrimSpace(usage)), roffText(strings.TrimSpace(desc)))
	}
	b.WriteString(".SH TOPICS\nThe same text is printed offline by \\fBlevelrail-cli docs\\fR \\fItopic\\fR.\n")
	for _, n := range docsTopicOrder {
		text, _ := docsTopic(prog, n)
		fmt.Fprintf(&b, ".SS %s\n.nf\n", roffText(n))
		for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
			b.WriteString(roffText(l) + "\n")
		}
		b.WriteString(".fi\n")
	}
	if len(groupPages) > 0 {
		b.WriteString(".SH SEE ALSO\n")
		for i, p := range groupPages {
			if i > 0 {
				b.WriteString(",\n")
			}
			fmt.Fprintf(&b, ".BR %s (1)", roffText(strings.TrimSuffix(p, ".1")))
		}
		b.WriteString("\n")
	}
	return b.String()
}
