package dbschema

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Verdicts on whether an older release still works with the schema as it is now.
const (
	VerdictNone     = "none"
	VerdictAdditive = "additive"
	VerdictUnknown  = "unknown"
	VerdictBreaking = "breaking"
)

var verdictRank = map[string]int{VerdictNone: 0, VerdictAdditive: 1, VerdictUnknown: 2, VerdictBreaking: 3}

// Worst returns the verdict a user must act on first. Unknown outranks every safe one.
func Worst(a, b string) string {
	// ref: b0b7829af4dc
	if verdictRank[b] > verdictRank[a] {
		return b
	}
	return a
}

// Codes for why a change breaks the older release. Callers turn them into sentences.
const (
	BreakRemoved         = "removed"
	BreakTypeChanged     = "type_changed"
	BreakNowRequired     = "now_required"
	BreakAddedRequired   = "added_required"
	BreakConstraintAdded = "constraint_added"
	BreakChanged         = "changed"
)

// Recorded is a change and when it was seen.
type Recorded struct {
	At     time.Time
	Change Change
}

// HistoryRow is one stored schema history entry: when it was read, its changes and the apps deployed before it.
type HistoryRow struct{ At, Changes, Deploys string }

// SinceRelease picks the changes made since a release of app finished at since. nextStart is when the
// next deploy of the app started, zero when there is none. covered says the history reaches back that far.
func SinceRelease(rows []HistoryRow, app string, since, nextStart time.Time) (changes []Recorded, covered bool, err error) {
	since = since.Truncate(time.Second)
	for _, row := range rows {
		at, err := time.Parse(time.RFC3339, row.At)
		if err != nil {
			return nil, false, fmt.Errorf("parse change time: %w", err)
		}
		if at.Before(since) {
			covered = true
			continue
		}
		var deploys []string
		var list []Change
		if err := json.Unmarshal([]byte(row.Changes), &list); err != nil {
			return nil, false, fmt.Errorf("decode changes: %w", err)
		}
		if err := json.Unmarshal([]byte(row.Deploys), &deploys); err != nil {
			return nil, false, fmt.Errorf("decode deploys: %w", err)
		}
		// Read after the release's own deploy and before the next one: the release was built for it.
		if slices.Contains(deploys, app) && (nextStart.IsZero() || at.Before(nextStart)) {
			covered = true
			continue
		}
		for _, c := range list {
			changes = append(changes, Recorded{At: at, Change: c})
		}
	}
	return changes, covered, nil
}

// Facts is what is known about one database since the release being rolled back to.
type Facts struct {
	// Why is set when the history cannot vouch for this database: it says what is missing.
	Why string
	// Changes are those recorded since the release, in any order.
	Changes []Recorded
}

// Break is one change the older release may trip over.
type Break struct {
	Recorded
	Why string
}

// Judge is breaking when a known change breaks the older release, even if the history is stale,
// and unknown when the history cannot prove anything better.
func Judge(f Facts) (string, []Break) {
	composed := Compose(f.Changes)
	var out []Break
	for _, c := range composed {
		if why := breaks(c.Change); why != "" {
			out = append(out, Break{Recorded: c, Why: why})
		}
	}
	switch {
	case len(out) > 0:
		return VerdictBreaking, out
	case f.Why != "":
		return VerdictUnknown, nil
	case len(composed) > 0:
		return VerdictAdditive, nil
	}
	return VerdictNone, nil
}

// Compose folds successive changes to one object into its net change, so an add then remove
// cancels. Changes inside a table that is itself new are dropped: the older release never saw it.
func Compose(in []Recorded) []Recorded {
	sorted := slices.Clone(in)
	slices.SortStableFunc(sorted, func(a, b Recorded) int { return a.At.Compare(b.At) })
	id := func(c Change) string {
		return c.Object + "\x00" + c.Schema + "\x00" + c.Table + "\x00" + c.Name
	}
	net := map[string]Recorded{}
	var order []string
	for _, r := range sorted {
		k := id(r.Change)
		old, ok := net[k]
		if !ok {
			net[k] = r
			order = append(order, k)
			continue
		}
		c := r.Change
		switch {
		case old.Change.Kind == ChangeAdded && c.Kind == ChangeRemoved:
			delete(net, k)
			order = slices.DeleteFunc(order, func(s string) bool { return s == k })
			continue
		case old.Change.Kind == ChangeAdded:
			c.Kind, c.Before = ChangeAdded, ""
		case c.Kind == ChangeRemoved:
			c.Before = old.Change.Before
		default:
			c.Kind, c.Before = ChangeChanged, old.Change.Before
			if c.Before == c.After {
				delete(net, k)
				order = slices.DeleteFunc(order, func(s string) bool { return s == k })
				continue
			}
		}
		net[k] = Recorded{At: r.At, Change: c}
	}
	newTables := map[string]bool{}
	for _, r := range net {
		if r.Change.Object == ObjectTable && r.Change.Kind == ChangeAdded {
			newTables[key(r.Change.Schema, r.Change.Name)] = true
		}
	}
	out := make([]Recorded, 0, len(order))
	for _, k := range order {
		r := net[k]
		if r.Change.Table != "" && newTables[key(r.Change.Schema, r.Change.Table)] {
			continue
		}
		out = append(out, r)
	}
	return out
}

func breaks(c Change) string {
	switch c.Object {
	case ObjectTable, ObjectView, ObjectSchema, ObjectSequence, ObjectEnum:
		if c.Kind == ChangeRemoved {
			return BreakRemoved
		}
		// A new view definition may have lost a column, and a new enum definition a label.
		if c.Kind == ChangeChanged && (c.Object == ObjectView || (c.Object == ObjectEnum && c.Unsupported)) {
			return BreakChanged
		}
	case ObjectColumn:
		return columnBreak(c)
	case ObjectConstraint:
		if c.Kind != ChangeRemoved && restricts(c.After) {
			return BreakConstraintAdded
		}
	case ObjectIndex:
		if c.Kind != ChangeRemoved && restricts(c.After) {
			return BreakConstraintAdded
		}
	}
	return ""
}

func restricts(definition string) bool {
	d := strings.ToUpper(definition)
	return strings.HasPrefix(d, "UNIQUE") || strings.HasPrefix(d, "CHECK") || strings.HasPrefix(d, "PRIMARY KEY") || strings.HasPrefix(d, "CREATE UNIQUE ")
}

// columnShape reads back the summary colSummary writes.
func columnShape(s string) (typ string, notNull, hasDefault bool) {
	typ = s
	for _, marker := range []string{" not null", " default ", " generated "} {
		if i := strings.Index(typ, marker); i >= 0 {
			typ = typ[:i]
		}
	}
	rest := s[len(typ):]
	return typ, strings.HasPrefix(rest, " not null"), strings.Contains(rest, " default ") || strings.Contains(rest, " generated ")
}

func columnBreak(c Change) string {
	switch c.Kind {
	case ChangeRemoved:
		return BreakRemoved
	case ChangeAdded:
		if _, notNull, hasDefault := columnShape(c.After); notNull && !hasDefault {
			return BreakAddedRequired
		}
		return ""
	}
	fromType, fromNotNull, fromDefault := columnShape(c.Before)
	toType, toNotNull, toDefault := columnShape(c.After)
	switch {
	case fromType != toType:
		return BreakTypeChanged
	case toNotNull && !toDefault && (!fromNotNull || fromDefault):
		return BreakNowRequired
	}
	return ""
}
