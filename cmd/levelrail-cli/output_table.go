package main

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/clistyle"
)

// statusTable is an aligned list with one state column; states holds one entry per row.
type statusTable struct {
	header []string
	rows   [][]string
	col    int
	states []markState
}

func (t *statusTable) add(state markState, cells ...string) {
	// ref: 4e95cc4f84d1
	t.rows, t.states = append(t.rows, cells), append(t.states, state)
}

func (t statusTable) write(out io.Writer) {
	style, unicode := outputStyler(out)
	t.render(out, style, unicode)
}

func (t statusTable) render(out io.Writer, style clistyle.Styler, unicode bool) {
	var buf bytes.Buffer
	tw := tabwriter.NewWriter(termWriter(&buf), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, strings.Join(t.header, "\t"))
	rows := make([][]string, len(t.rows))
	for i, r := range t.rows {
		rows[i] = append([]string(nil), r...)
		rows[i][t.col] = markText(style, unicode, t.states[i], r[t.col])
		_, _ = fmt.Fprintln(tw, strings.Join(rows[i], "\t"))
	}
	_ = tw.Flush()
	// Painted after alignment: escape codes would count towards column width.
	for i, line := range strings.SplitAfter(buf.String(), "\n") {
		if row := i - 1; row >= 0 && row < len(rows) && style.Mode() != clistyle.ModeNone {
			line = paintCell(line, rows[row], t.col, style, t.states[row])
		}
		_, _ = io.WriteString(out, line)
	}
}

// paintCell skips the earlier cells first, so a name equal to the state word is left alone.
func paintCell(line string, cells []string, col int, style clistyle.Styler, state markState) string {
	pos := 0
	for _, c := range cells[:col] {
		i := strings.Index(line[pos:], c)
		if i < 0 {
			return line
		}
		pos += i + len(c)
	}
	return line[:pos] + strings.Replace(line[pos:], cells[col], paintMark(style, state, cells[col]), 1)
}

// variantMark maps the server's status badge variant to a mark.
func variantMark(variant string) markState {
	switch variant {
	case "success":
		return markOK
	case "destructive":
		return markFail
	}
	return markIdle
}

// databaseStateMark follows databaseListState, so the mark never contradicts the word.
func databaseStateMark(d databaseResource) markState {
	switch {
	case d.ProvisionState == "failed":
		return markFail
	case d.ProvisionState == "pending":
		return markWarn
	case d.Sleeping || d.Suspended || d.Status == nil:
		return markIdle
	}
	return variantMark(d.Status.Variant)
}

func nodeStatusMark(status string) markState {
	switch status {
	case "online":
		return markOK
	case "offline":
		return markFail
	case "pending":
		return markWarn
	}
	return markIdle
}
