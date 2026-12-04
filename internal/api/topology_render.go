package api

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode"
)

const (
	topologyFormatJSON    = "json"
	topologyFormatMermaid = "mermaid"
	topologyFormatDOT     = "dot"
)

var mermaidEscaper = strings.NewReplacer("#", "#35;", `"`, "#quot;", "&", "#amp;", "<", "#lt;", ">", "#gt;", "`", "#96;", `\`, "#92;")

var dotEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// flatLabel removes line breaks and other control or format runes, which no
// quoting rule of either language covers.
func flatLabel(s string) string {
	// ref: a9fa8e00747b
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, s)
}

// renderTopology draws a sorted graph. Node ids are positional so that no
// stored name ever reaches the output outside an escaped label.
func renderTopology(g topologyGraph, format string) string {
	sortTopologyGraph(&g)
	ids := make(map[string]string, len(g.Nodes))
	var b strings.Builder
	dot := format == topologyFormatDOT
	if dot {
		b.WriteString("digraph topology {\n  rankdir=LR;\n")
	} else {
		b.WriteString("flowchart LR\n")
	}
	for i, n := range g.Nodes {
		id := fmt.Sprintf("n%d", i)
		ids[n.ID] = id
		label := flatLabel(n.Kind + ": " + n.Label)
		if dot {
			fmt.Fprintf(&b, "  %s [label=\"%s\"];\n", id, dotEscaper.Replace(label))
		} else {
			fmt.Fprintf(&b, "  %s[\"%s\"]\n", id, mermaidEscaper.Replace(label))
		}
	}
	for _, e := range g.Edges {
		from, to := ids[e.From], ids[e.To]
		if from == "" || to == "" {
			continue
		}
		if dot {
			fmt.Fprintf(&b, "  %s -> %s [label=\"%s\"];\n", from, to, e.Kind)
		} else {
			fmt.Fprintf(&b, "  %s -->|%s| %s\n", from, e.Kind, to)
		}
	}
	if dot {
		b.WriteString("}\n")
	}
	return b.String()
}

// topologyFormat reads ?format=, writing a 400 for an unknown value.
func topologyFormat(w http.ResponseWriter, r *http.Request) (string, bool) {
	switch f := r.URL.Query().Get("format"); f {
	case "", topologyFormatJSON:
		return topologyFormatJSON, true
	case topologyFormatMermaid, topologyFormatDOT:
		return f, true
	}
	writeError(w, http.StatusBadRequest, "format must be json, mermaid or dot")
	return "", false
}

func writeTopology(w http.ResponseWriter, g topologyGraph, format string) {
	if format == topologyFormatJSON {
		writeJSON(w, http.StatusOK, g)
		return
	}
	contentType := "text/plain; charset=utf-8"
	if format == topologyFormatDOT {
		contentType = "text/vnd.graphviz; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, renderTopology(g, format))
}
