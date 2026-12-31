package nlquery

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// Column is all of one column that may reach a provider.
type Column struct {
	Name string
	Type string
}

// Table is all of one table that may reach a provider. It is built field by
// field from the loaded schema: defaults, index definitions and row
// statistics hold data and have no place to go here.
type Table struct {
	Schema  string
	Name    string
	Columns []Column
}

// Reduce keeps names and types only, within the table and column limits.
// Tables named like the question are kept first; cut reports anything left out.
func Reduce(nodes []dbviewer.SchemaNode, question string, maxTables, maxColumns int) (tables []Table, cut bool) {
	var all []Table
	for _, n := range nodes {
		for _, t := range n.Tables {
			out := Table{Schema: cleanName(n.Name), Name: cleanName(t.Name), Columns: make([]Column, 0, len(t.Columns))}
			for _, c := range t.Columns {
				out.Columns = append(out.Columns, Column{Name: cleanName(c.Name), Type: cleanType(c.Type)})
			}
			all = append(all, out)
		}
	}
	words := questionWords(question)
	if (maxTables > 0 && len(all) > maxTables) || (maxColumns > 0 && countColumns(all) > maxColumns) {
		slices.SortStableFunc(all, func(a, b Table) int { return cmp.Compare(score(b, words), score(a, words)) })
	}
	if maxTables > 0 && len(all) > maxTables {
		all, cut = all[:maxTables], true
	}
	if maxColumns <= 0 {
		return all, cut
	}
	left := maxColumns
	for i := range all {
		if len(all[i].Columns) > left {
			all[i].Columns, cut = all[i].Columns[:left], true
		}
		left -= len(all[i].Columns)
	}
	return all, cut
}

func countColumns(tables []Table) int {
	n := 0
	for _, t := range tables {
		n += len(t.Columns)
	}
	return n
}

func cleanName(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) }), " ")
}

// cleanType drops the argument list of a type that quotes values, such as
// MySQL enum and set or ClickHouse Enum8, because those values are data.
func cleanType(s string) string {
	if strings.ContainsAny(s, "'\"`") {
		s, _, _ = strings.Cut(s, "(")
		if strings.ContainsAny(s, "'\"`") {
			return "other"
		}
	}
	return cleanName(s)
}

func questionWords(q string) []string {
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return slices.DeleteFunc(words, func(w string) bool { return len(w) < 3 })
}

func score(t Table, words []string) int {
	name, n := strings.ToLower(t.Name), 0
	for _, w := range words {
		if strings.Contains(name, strings.TrimSuffix(w, "s")) {
			n += 3
		}
		for _, c := range t.Columns {
			if strings.EqualFold(c.Name, w) {
				n++
				break
			}
		}
	}
	return n
}
