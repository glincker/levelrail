package dbschema

import (
	"testing"
	"time"
)

func TestJudge(t *testing.T) {
	at := func(minute int, c Change) Recorded {
		return Recorded{At: time.Unix(int64(minute)*60, 0), Change: c}
	}
	col := func(kind, before, after string) Change {
		return Change{Object: ObjectColumn, Kind: kind, Schema: "public", Table: "orders", Name: "total", Before: before, After: after}
	}
	newTable := Change{Object: ObjectTable, Kind: ChangeAdded, Schema: "public", Name: "orders"}
	tests := []struct {
		name  string
		facts Facts
		want  string
		why   string
	}{
		{"nothing changed", Facts{}, VerdictNone, ""},
		{"nothing known", Facts{Why: "never checked"}, VerdictUnknown, ""},
		{"removed column", Facts{Changes: []Recorded{at(1, col(ChangeRemoved, "integer", ""))}}, VerdictBreaking, BreakRemoved},
		{"breaking wins over stale", Facts{Why: "stale", Changes: []Recorded{at(1, col(ChangeRemoved, "integer", ""))}}, VerdictBreaking, BreakRemoved},
		{"type change", Facts{Changes: []Recorded{at(1, col(ChangeChanged, "integer", "text"))}}, VerdictBreaking, BreakTypeChanged},
		{"becomes required", Facts{Changes: []Recorded{at(1, col(ChangeChanged, "integer", "integer not null"))}}, VerdictBreaking, BreakNowRequired},
		{"added required", Facts{Changes: []Recorded{at(1, col(ChangeAdded, "", "integer not null"))}}, VerdictBreaking, BreakAddedRequired},
		{"added with default", Facts{Changes: []Recorded{at(1, col(ChangeAdded, "", "integer not null default 0"))}}, VerdictAdditive, ""},
		{"added nullable", Facts{Changes: []Recorded{at(1, col(ChangeAdded, "", "integer"))}}, VerdictAdditive, ""},
		{"added then removed", Facts{Changes: []Recorded{at(2, col(ChangeRemoved, "integer", "")), at(1, col(ChangeAdded, "", "integer"))}}, VerdictNone, ""},
		{"changed and changed back", Facts{Changes: []Recorded{at(1, col(ChangeChanged, "integer", "text")), at(2, col(ChangeChanged, "text", "integer"))}}, VerdictNone, ""},
		{"required column of a new table", Facts{Changes: []Recorded{at(1, newTable), at(2, col(ChangeAdded, "", "integer not null"))}}, VerdictAdditive, ""},
		{"unique index", Facts{Changes: []Recorded{at(1, Change{Object: ObjectIndex, Kind: ChangeAdded, Name: "u", After: "CREATE UNIQUE INDEX u ON orders (total)"})}}, VerdictBreaking, BreakConstraintAdded},
		{"check constraint", Facts{Changes: []Recorded{at(1, Change{Object: ObjectConstraint, Kind: ChangeAdded, Name: "c", After: "CHECK (total > 0)"})}}, VerdictBreaking, BreakConstraintAdded},
		{"plain index", Facts{Changes: []Recorded{at(1, Change{Object: ObjectIndex, Kind: ChangeAdded, Name: "i", After: "CREATE INDEX i ON orders (total)"})}}, VerdictAdditive, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, breaks := Judge(tt.facts)
			why := ""
			if len(breaks) > 0 {
				why = breaks[0].Why
			}
			if got != tt.want || why != tt.why {
				t.Fatalf("Judge = %q %q, want %q %q", got, why, tt.want, tt.why)
			}
		})
	}
	if Worst(VerdictAdditive, VerdictUnknown) != VerdictUnknown || Worst(VerdictBreaking, VerdictUnknown) != VerdictBreaking {
		t.Fatal("unknown must outrank safe verdicts and breaking must outrank unknown")
	}
}
