package dbviewer

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

const mysqlUserColumns = `<resultset><row><field name="column_name">id</field></row><row><field name="column_name">v</field></row></resultset>`

func TestTablePage_MySQLEmptyTableKeepsColumns(t *testing.T) {
	f := &editExec{outs: []string{mysqlUserColumns, `<?xml version="1.0"?><resultset statement="SELECT"></resultset>`}}
	p, err := editTarget(DialectMySQL, f).TablePage(context.Background(), PageQuery{Schema: "app", Table: "t"})
	if err != nil || !slices.Equal(p.Columns, []string{"id", "v"}) || len(p.Rows) != 0 {
		t.Errorf("columns = %v, rows = %v, err = %v", p.Columns, p.Rows, err)
	}
}

func TestTablePage_MySQLShowsRawBytesEscaped(t *testing.T) {
	row := "<resultset><row><field name=\"id\">\x11\"3\x00\xaa\xff</field><field name=\"v\">a\tb \x1b[0m &lt;é&gt; \U0001F600</field></row></resultset>"
	f := &editExec{outs: []string{mysqlUserColumns, row}}
	p, err := editTarget(DialectMySQL, f).TablePage(context.Background(), PageQuery{Schema: "app", Table: "t"})
	if err != nil || len(p.Rows) != 1 {
		t.Fatalf("rows = %v, err = %v", p.Rows, err)
	}
	if got, want := *p.Rows[0][0], `\x11"3\x00\xAA\xFF`; got != want {
		t.Errorf("binary = %q, want %q", got, want)
	}
	if got, want := *p.Rows[0][1], "a\tb "+`\x1B[0m`+" <é> \U0001F600"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	res, err := parseXML(iotest.OneByteReader(strings.NewReader(row)), editTarget(DialectMySQL, nil).Limits)
	if err != nil || *res.Rows[0][1] != *p.Rows[0][1] {
		t.Errorf("a reader that returns one byte at a time gives %+v, err = %v", res.Rows, err)
	}
}
