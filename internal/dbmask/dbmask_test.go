package dbmask

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeExec struct {
	catalog string
	apply   string
	err     error
	scripts []string
}

func (f *fakeExec) SQL(_ context.Context, _, script string) (string, error) {
	f.scripts = append(f.scripts, script)
	if len(f.scripts) == 1 {
		return f.catalog, nil
	}
	return f.apply, f.err
}

const cat = `{"columns":[{"s":"public","t":"users","c":"email","type":"text","len":0,"notnull":true,"generated":false,"kind":"r","always":false},{"s":"public","t":"users","c":"age","type":"int4","len":0,"notnull":false,"generated":false,"kind":"r","always":false},{"s":"public","t":"users","c":"code","type":"varchar","len":8,"notnull":false,"generated":false,"kind":"r","always":false}],"matviews":[]}`

func TestValidate(t *testing.T) {
	bad := [][]Rule{
		{{Table: "", Column: "a", Transform: Null}},
		{{Table: "t", Column: "a", Transform: "drop"}},
		{{Table: "t", Column: "a\x00", Transform: Null}},
		{{Table: "t", Column: "a", Transform: Fixed, Value: "x\ny"}},
		{{Table: "t", Column: "a", Transform: Null, Value: "x"}},
		{{Table: strings.Repeat("a", 64), Column: "a", Transform: Null}},
		{{Table: "t", Column: "a", Transform: Null}, {Schema: "public", Table: "t", Column: "a", Transform: Hash}},
	}
	for i, rules := range bad {
		if _, err := Validate(rules); !errors.Is(err, ErrInvalidRule) {
			t.Errorf("case %d: err = %v", i, err)
		}
	}
	got, err := Validate([]Rule{{Table: "t", Column: "a", Transform: Null}})
	if err != nil || got[0].Schema != "public" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestScriptQuotesIdentifiersAndValues(t *testing.T) {
	s := script([]Rule{{Schema: `s"x`, Table: `t"; DROP TABLE y; --`, Column: "c", Transform: Fixed, Value: `a'); DROP TABLE z; --\`}}, "salt", nil)
	for _, want := range []string{`"s""x"."t""; DROP TABLE y; --"`, `'a''); DROP TABLE z; --\'`, "SET standard_conforming_strings = on", "BEGIN;", "COMMIT;"} {
		if !strings.Contains(s, want) {
			t.Errorf("script lacks %q:\n%s", want, s)
		}
	}
}

func TestApplyRefusals(t *testing.T) {
	cases := map[string]Rule{
		"column not found":    {Table: "users", Column: "emial", Transform: Null},
		"table not found":     {Table: "nope", Column: "email", Transform: Null},
		"does not allow":      {Table: "users", Column: "email", Transform: Null},
		"needs a text":        {Table: "users", Column: "age", Transform: Hash},
		"column is too short": {Table: "users", Column: "code", Transform: FakeEmail},
	}
	for want, r := range cases {
		f := &fakeExec{catalog: cat}
		_, err := Apply(context.Background(), f, "postgres", "c", []Rule{r})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v", want, err)
		}
		if len(f.scripts) > 1 {
			t.Errorf("%s: data was touched", want)
		}
	}
	if _, err := Apply(context.Background(), &fakeExec{}, "mysql", "c", []Rule{{Table: "t", Column: "c", Transform: Null}}); !errors.Is(err, ErrUnsupportedEngine) {
		t.Errorf("mysql err = %v", err)
	}
	if _, err := Apply(context.Background(), &fakeExec{}, "postgres", "c", nil); !errors.Is(err, ErrInvalidRule) {
		t.Errorf("empty err = %v", err)
	}
}

func TestApplyReportsCountsAndHidesEngineText(t *testing.T) {
	rules := []Rule{{Table: "users", Column: "email", Transform: FakeEmail}}
	rep, err := Apply(context.Background(), &fakeExec{catalog: cat, apply: "levelrail_mask|0|7\n"}, "postgres", "c", rules)
	if err != nil || len(rep) != 1 || rep[0].Rows != 7 {
		t.Fatalf("rep = %+v %v", rep, err)
	}
	if got := rep.Summary(); got != "masked public.users.email (fake_email, 7 rows)" {
		t.Errorf("summary = %q", got)
	}
	_, err = Apply(context.Background(), &fakeExec{catalog: cat, err: errors.New("Key (email)=(secret@x.com) exists")}, "postgres", "c", rules)
	var se *SafeError
	if !errors.As(err, &se) || strings.Contains(se.Reason, "secret@x.com") {
		t.Errorf("err = %v", err)
	}
	if _, err := Apply(context.Background(), &fakeExec{catalog: cat, apply: ""}, "postgres", "c", rules); err == nil {
		t.Error("missing confirmation must fail")
	}
}

func TestStoredRoundTripUsesReleasedKinds(t *testing.T) {
	want := []Rule{{Schema: "public", Table: "t", Column: "a", Transform: Fixed, Value: "x"}}
	rows, err := ToStored(want, func() (string, error) { return "id", nil })
	if err != nil || rows[0].Kind != storedFake {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	got, err := FromStored(rows)
	if err != nil || len(got) != 1 || got[0] != want[0] {
		t.Fatalf("got %+v, %v", got, err)
	}
	rows[0].Params = `{"schema":"public","table":"t","column":"a","type":"other"}`
	if _, err := FromStored(rows); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("unknown fake type: err = %v", err)
	}
}

func TestUncoveredNamesAreUnambiguous(t *testing.T) {
	rules := []Rule{{Schema: "public", Table: "users", Column: "email", Transform: FakeEmail}}
	columns := []string{columnName("public", "users", "email"), columnName("public", "users", "id"), columnName("public", "a.b", "c"), columnName("public", "a", "b.c")}
	got := Uncovered(columns, []string{"public.users.id", columnName("public", "a", "b.c")}, rules)
	if len(got) != 1 || got[0] != `"public"."a.b"."c"` {
		t.Fatalf("uncovered = %q", got)
	}
}
