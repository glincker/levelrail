package datamigrate

import "strings"

type sqliteLeftover struct{ kind, name, sql string }

// sqliteLeftoverSQL renders what a move leaves behind as a file to review and
// run by hand. Triggers and virtual tables stay commented: Postgres cannot run them.
func sqliteLeftoverSQL(items []sqliteLeftover) string {
	// ref: 319ac99c9950
	var b strings.Builder
	for _, o := range items {
		stmt := strings.TrimRight(strings.TrimSpace(o.sql), ";")
		if stmt == "" {
			continue
		}
		name := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' {
				return ' '
			}
			return r
		}, o.name)
		b.WriteString("\n-- " + o.kind + " " + name + "\n")
		if o.kind == "trigger" || o.kind == "virtual table" {
			b.WriteString("-- SQLite syntax, rewrite for PostgreSQL before running:\n")
			for _, line := range strings.Split(stmt, "\n") {
				b.WriteString("-- " + strings.TrimRight(line, "\r") + "\n")
			}
			continue
		}
		b.WriteString(stmt + ";\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return "-- Objects the move did not create. Review before running: SQLite and PostgreSQL differ.\n" + b.String()
}
