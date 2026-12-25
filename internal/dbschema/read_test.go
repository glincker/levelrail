package dbschema

import (
	"context"
	"encoding/csv"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbviewer"
)

// catalogStub answers the four catalog queries, each with one JSON cell per row.
type catalogStub struct{ relations, sequences, schemas, enums []string }

func (s catalogStub) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	script, _ := io.ReadAll(in)
	rows := s.schemas
	switch {
	case strings.Contains(string(script), "pg_get_viewdef"):
		rows = s.relations
	case strings.Contains(string(script), "pg_sequence"):
		rows = s.sequences
	case strings.Contains(string(script), "pg_enum"):
		rows = s.enums
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"json_agg"})
	for _, r := range rows {
		_ = w.Write([]string{r})
	}
	w.Flush()
	return io.NopCloser(strings.NewReader(b.String())), nil
}

func TestReadMarksEveryCutAsTruncated(t *testing.T) {
	long := `["` + strings.Repeat("x", 5000) + `"]`
	for name, tc := range map[string]struct {
		stub catalogStub
		want bool
	}{
		"complete":           {catalogStub{[]string{`[{"schema":"public","name":"a","kind":"r"}]`}, []string{`[{"name":"s1"},{"name":"s2"}]`}, []string{`["a","b"]`}, []string{`[{"name":"e1","labels":["x"]}]`}}, false},
		"relation rows cut":  {catalogStub{relations: []string{`[]`, `[]`, `[]`}}, true},
		"sequences over cap": {catalogStub{sequences: []string{`[{"name":"s1"},{"name":"s2"},{"name":"s3"}]`}}, true},
		"enums over cap":     {catalogStub{enums: []string{`[{"name":"e1"},{"name":"e2"},{"name":"e3"}]`}}, true},
		"schemas over cap":   {catalogStub{schemas: []string{`["a","b","c"]`}}, true},
		"sequences byte cap": {catalogStub{sequences: []string{long}}, true},
		"schemas byte cap":   {catalogStub{schemas: []string{long}}, true},
	} {
		tg := dbviewer.Target{Exec: tc.stub, Dialect: dbviewer.DialectPostgres, Limits: dbviewer.Limits{MaxRows: 2, MaxBytes: 4096, MaxCellBytes: 64, Timeout: time.Second}}
		snap, err := Read(t.Context(), tg, 2)
		if err != nil || snap.Truncated != tc.want || len(snap.Sequences) > 2 || len(snap.Schemas) > 2 || len(snap.Enums) > 2 {
			t.Errorf("%s: truncated %v want %v, %d sequences, %d schemas, err %v", name, snap.Truncated, tc.want, len(snap.Sequences), len(snap.Schemas), err)
		}
	}
	// The cap must count only what is reported, so the filter sits inside the limited query.
	if sql := sequencesSQL(3); strings.Index(sql, "pg_toast") > strings.Index(sql, "LIMIT 3") || strings.Index(sql, "deptype") > strings.Index(sql, "LIMIT 3") {
		t.Errorf("sequence filter runs after LIMIT: %s", sql)
	}
}

func TestDiffTruncatedEmitsNoRemovals(t *testing.T) {
	for _, side := range []string{"base", "head"} {
		base, head := baseSnap(), headSnap()
		base.Schemas = []string{"gone"}
		base.Sequences = append(base.Sequences, Sequence{Schema: "public", Name: "s_gone", Type: "bigint"})
		base.Truncated, head.Truncated = side == "base", side == "head"
		r := Diff(base, head)
		if r.Summary.Removed != 0 || r.Summary.Added == 0 || !r.Truncated {
			t.Errorf("%s: summary %+v truncated %v", side, r.Summary, r.Truncated)
		}
		if strings.Contains(r.SQL, "DROP ") && strings.Contains(strings.ReplaceAll(r.SQL, "DROP NOT NULL", ""), "DROP ") {
			t.Errorf("%s: SQL drops something: %s", side, r.SQL)
		}
		if !strings.HasPrefix(r.SQL, Header+"\n"+TruncatedWarning+"\n") {
			t.Errorf("%s: no warning in the header: %s", side, r.SQL)
		}
	}
	if strings.Contains(Diff(baseSnap(), headSnap()).SQL, TruncatedWarning) {
		t.Error("a full read carries the warning")
	}
}
