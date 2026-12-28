package alerting

import (
	"encoding/csv"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Delivery conditions and formats of a scheduled SQL report.
const (
	SQLReportAlways = "always"
	SQLReportRows   = "rows"
	SQLReportMatch  = "match"

	SQLReportTable = "table"
	SQLReportCSV   = "csv"
)

var sqlReportOps = []string{"=", "!=", ">", "<", "contains"}

// SQLReport is what to send and when.
type SQLReport struct {
	When        string
	Format      string
	MatchColumn string
	MatchOp     string
	MatchValue  string
}

// SQLReportData is one query result. A nil cell is SQL NULL.
type SQLReportData struct {
	Title     string
	Columns   []string
	Rows      [][]*string
	Truncated bool
}

// Validate checks the report's settings.
func (r SQLReport) Validate() error {
	// ref: a5e506d9299f
	if r.Format != SQLReportTable && r.Format != SQLReportCSV {
		return fmt.Errorf("format must be %q or %q", SQLReportTable, SQLReportCSV)
	}
	switch r.When {
	case SQLReportAlways, SQLReportRows:
		return nil
	case SQLReportMatch:
		if r.MatchColumn == "" || !slices.Contains(sqlReportOps, r.MatchOp) {
			return fmt.Errorf("a match condition needs a column and one of %s", strings.Join(sqlReportOps, " "))
		}
		return nil
	}
	return fmt.Errorf("when must be %q, %q or %q", SQLReportAlways, SQLReportRows, SQLReportMatch)
}

// Due reports whether the result should be sent. A missing match column is an error, not silence.
func (r SQLReport) Due(d SQLReportData) (bool, error) {
	switch r.When {
	case SQLReportAlways:
		return true, nil
	case SQLReportRows:
		return len(d.Rows) > 0, nil
	}
	i := slices.Index(d.Columns, r.MatchColumn)
	if i < 0 {
		return false, fmt.Errorf("the result has no column %q", r.MatchColumn)
	}
	for _, row := range d.Rows {
		if i < len(row) && row[i] != nil && sqlReportMatches(*row[i], r.MatchOp, r.MatchValue) {
			return true, nil
		}
	}
	return false, nil
}

func sqlReportMatches(cell, op, want string) bool {
	if op == "contains" {
		return strings.Contains(cell, want)
	}
	cmp := strings.Compare(cell, want)
	a, errA := strconv.ParseFloat(cell, 64)
	b, errB := strconv.ParseFloat(want, 64)
	if errA == nil && errB == nil {
		switch {
		case a < b:
			cmp = -1
		case a > b:
			cmp = 1
		default:
			cmp = 0
		}
	}
	switch op {
	case "=":
		return cmp == 0
	case "!=":
		return cmp != 0
	case ">":
		return cmp > 0
	case "<":
		return cmp < 0
	}
	return false
}

// csvCell stops a spreadsheet from running a cell as a formula.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return "'" + s
		}
	}
	return s
}

// Text renders the result, keeping as many whole rows as fit in maxBytes and maxRows.
func (r SQLReport) Text(d SQLReportData, maxRows, maxBytes int) string {
	line := func(cells []string) string {
		if r.Format == SQLReportCSV {
			var b strings.Builder
			w := csv.NewWriter(&b)
			for i := range cells {
				cells[i] = csvCell(cells[i])
			}
			_ = w.Write(cells)
			w.Flush()
			return b.String()
		}
		for i := range cells {
			cells[i] = strings.ReplaceAll(strings.ReplaceAll(cells[i], "\n", " "), "|", "/")
		}
		return strings.Join(cells, " | ") + "\n"
	}
	var b strings.Builder
	b.WriteString(line(slices.Clone(d.Columns)))
	shown := 0
	for _, row := range d.Rows {
		if shown >= maxRows {
			break
		}
		cells := make([]string, len(row))
		for i, v := range row {
			if v != nil {
				cells[i] = *v
			}
		}
		next := line(cells)
		if b.Len()+len(next) > maxBytes {
			break
		}
		b.WriteString(next)
		shown++
	}
	head := fmt.Sprintf("%s: %d rows", d.Title, len(d.Rows))
	if shown < len(d.Rows) || d.Truncated {
		head += fmt.Sprintf(" (showing %d, result cut)", shown)
	}
	return head + "\n" + b.String()
}
