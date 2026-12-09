package dbviewer

import (
	"errors"
	"testing"
)

func watchCell(s string) *string { return &s }

func TestHoldsAndFirstCell(t *testing.T) {
	prev := 5.0
	cases := []struct {
		cond      string
		threshold float64
		value     float64
		prev      *float64
		want      bool
	}{
		{WatchAbove, 10, 11, nil, true},
		{WatchAbove, 10, 10, nil, false},
		{WatchBelow, 10, 9, nil, true},
		{WatchEquals, 3, 3, nil, true},
		{WatchChanges, 0, 6, &prev, true},
		{WatchChanges, 0, 5, &prev, false},
		{WatchChanges, 0, 6, nil, false},
		{"bogus", 0, 1, nil, false},
	}
	for _, c := range cases {
		if got := WatchHolds(c.cond, c.threshold, c.value, c.prev); got != c.want {
			t.Errorf("WatchHolds(%s, %v, %v) = %v, want %v", c.cond, c.threshold, c.value, got, c.want)
		}
	}
	v, err := WatchFirstCell(Result{Rows: [][]*string{{watchCell(" 42.5 "), watchCell("x")}}})
	if err != nil || v != 42.5 {
		t.Fatalf("WatchFirstCell = %v, %v", v, err)
	}
	for name, res := range map[string]Result{
		"empty": {},
		"null":  {Rows: [][]*string{{nil}}},
		"text":  {Rows: [][]*string{{watchCell("abc")}}},
		"nan":   {Rows: [][]*string{{watchCell("NaN")}}},
	} {
		if _, err := WatchFirstCell(res); err == nil {
			t.Errorf("%s: want an error, not a value", name)
		}
	}
}

func TestCheckReadOnlyRefusesWrites(t *testing.T) {
	if _, err := WatchCheckReadOnly(DialectPostgres, "SELECT count(*) FROM orders"); err != nil {
		t.Fatalf("select refused: %v", err)
	}
	for _, sql := range []string{
		"DELETE FROM orders",
		"UPDATE orders SET paid = true",
		"SELECT 1; DROP TABLE orders",
		"SHOW server_version",
		"EXPLAIN SELECT 1",
	} {
		if _, err := WatchCheckReadOnly(DialectPostgres, sql); !errors.Is(err, ErrWatchNotReadOnly) {
			t.Errorf("%q: err = %v, want ErrWatchNotReadOnly", sql, err)
		}
	}
}
