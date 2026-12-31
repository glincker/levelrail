package dbviewer

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// ForeignKeys lists every user foreign key in the database. ClickHouse has none.
func (t Target) ForeignKeys(ctx context.Context) ([]ForeignKey, error) {
	switch t.Dialect {
	case DialectClickHouse:
		return []ForeignKey{}, nil
	case DialectPostgres:
		filter := strings.ReplaceAll(pgSystemFilter, "n.nspname", "cn.nspname")
		res, err := t.RunTrusted(ctx, `SELECT COALESCE(json_agg(f ORDER BY f.schema, f."table", f.name), '[]'::json) FROM (`+pgForeignKeySQL+filter+`) f`)
		if err != nil {
			return nil, err
		}
		out := []ForeignKey{}
		if len(res.Rows) == 0 || len(res.Rows[0]) == 0 || res.Rows[0][0] == nil {
			return out, nil
		}
		if err := json.Unmarshal([]byte(*res.Rows[0][0]), &out); err != nil {
			return nil, fmt.Errorf("dbviewer: decode foreign keys: %w", err)
		}
		return out, nil
	default:
		return t.mysqlForeignKeys(ctx, mysqlSystemFilter)
	}
}

// Defaults and index definitions are left out of both exports: they can hold literal values.

var markdownEscaper = strings.NewReplacer(`\`, `\\`, "|", `\|`, "`", "\\`", "<", "&lt;", "\r", " ", "\n", " ")

func md(s string) string { return markdownEscaper.Replace(s) }

// SchemaMarkdown renders the structure of a database as Markdown.
func SchemaMarkdown(database string, nodes []SchemaNode, fks []ForeignKey) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Schema of %s\n", md(database))
	byTable := map[[2]string][]ForeignKey{}
	for _, fk := range sortedForeignKeys(fks) {
		k := [2]string{fk.Schema, fk.Table}
		byTable[k] = append(byTable[k], fk)
	}
	for _, n := range nodes {
		for _, tb := range n.Tables {
			fmt.Fprintf(&b, "\n## %s.%s (%s)\n\n", md(n.Name), md(tb.Name), md(tb.Kind))
			b.WriteString("| Column | Type | Nullable | Key |\n| --- | --- | --- | --- |\n")
			for _, c := range tb.Columns {
				null, key := "no", ""
				if c.Nullable {
					null = "yes"
				}
				if c.PrimaryKey {
					key = "PK"
				}
				fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", md(c.Name), md(c.Type), null, key)
			}
			if keys := byTable[[2]string{n.Name, tb.Name}]; len(keys) > 0 {
				b.WriteString("\nForeign keys:\n\n")
				for _, fk := range keys {
					fmt.Fprintf(&b, "- %s: (%s) references %s.%s (%s)\n", md(fk.Name), md(strings.Join(fk.Columns, ", ")),
						md(fk.RefSchema), md(fk.RefTable), md(strings.Join(fk.RefColumns, ", ")))
				}
			}
		}
	}
	return b.String()
}

var mermaidEscaper = strings.NewReplacer(`"`, "'", "|", "#124;", "\r", " ", "\n", " ")

func mermaidLabel(s string) string { return mermaidEscaper.Replace(s) }

// mermaidWord reduces s to the characters an erDiagram attribute type or name accepts.
func mermaidWord(s string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("_-()[]", r):
			return r
		}
		return '_'
	}, s)
	if out == "" || (out[0] != '_' && (out[0]|0x20 < 'a' || out[0]|0x20 > 'z')) {
		out = "_" + out
	}
	return out
}

// SchemaMermaid renders the structure of a database as a Mermaid erDiagram.
func SchemaMermaid(nodes []SchemaNode, fks []ForeignKey) string {
	var b strings.Builder
	b.WriteString("erDiagram\n")
	ids := map[[2]string]string{}
	foreign := map[[3]string]bool{}
	for _, fk := range fks {
		for _, c := range fk.Columns {
			foreign[[3]string{fk.Schema, fk.Table, c}] = true
		}
	}
	for _, n := range nodes {
		for _, tb := range n.Tables {
			id := fmt.Sprintf("t%d", len(ids)+1)
			ids[[2]string{n.Name, tb.Name}] = id
			fmt.Fprintf(&b, "    %s[\"%s.%s\"]", id, mermaidLabel(n.Name), mermaidLabel(tb.Name))
			if len(tb.Columns) == 0 {
				b.WriteString("\n")
				continue
			}
			b.WriteString(" {\n")
			for _, c := range tb.Columns {
				name := mermaidWord(c.Name)
				fmt.Fprintf(&b, "        %s %s", mermaidWord(c.Type), name)
				var keys []string
				if c.PrimaryKey {
					keys = append(keys, "PK")
				}
				if foreign[[3]string{n.Name, tb.Name, c.Name}] {
					keys = append(keys, "FK")
				}
				if len(keys) > 0 {
					b.WriteString(" " + strings.Join(keys, ", "))
				}
				if name != c.Name {
					fmt.Fprintf(&b, " \"%s\"", mermaidLabel(c.Name))
				}
				b.WriteString("\n")
			}
			b.WriteString("    }\n")
		}
	}
	for _, fk := range sortedForeignKeys(fks) {
		child, okChild := ids[[2]string{fk.Schema, fk.Table}]
		parent, okParent := ids[[2]string{fk.RefSchema, fk.RefTable}]
		if okChild && okParent {
			fmt.Fprintf(&b, "    %s }o--|| %s : \"%s\"\n", child, parent, mermaidLabel(fk.Name))
		}
	}
	return b.String()
}

func sortedForeignKeys(fks []ForeignKey) []ForeignKey {
	out := append([]ForeignKey(nil), fks...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Schema != b.Schema {
			return a.Schema < b.Schema
		}
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		return a.Name < b.Name
	})
	return out
}
