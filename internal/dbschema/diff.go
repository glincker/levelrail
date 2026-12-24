package dbschema

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
)

// Kinds of change and of object, as they appear in the API.
const (
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
	ChangeChanged = "changed"

	ObjectSchema     = "schema"
	ObjectTable      = "table"
	ObjectColumn     = "column"
	ObjectIndex      = "index"
	ObjectConstraint = "constraint"
	ObjectView       = "view"
	ObjectSequence   = "sequence"
	ObjectEnum       = "enum"
)

// Change is one difference. Table is set for columns, indexes and constraints.
type Change struct {
	Object string `json:"object"`
	Kind   string `json:"kind"`
	Schema string `json:"schema"`
	Table  string `json:"table,omitempty"`
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// BeforeKind and AfterKind name the view kind when it matters, so a kind change is visible.
	BeforeKind string `json:"before_kind,omitempty"`
	AfterKind  string `json:"after_kind,omitempty"`
	// Unsupported marks a change the generator cannot turn into a statement; the SQL carries a comment instead.
	Unsupported bool `json:"unsupported,omitempty"`
	// DataLoss marks a change whose statement deletes stored data or may shorten it.
	DataLoss bool `json:"data_loss,omitempty"`
}

// Summary counts the changes by kind.
type Summary struct {
	Added   int `json:"added"`
	Removed int `json:"removed"`
	Changed int `json:"changed"`
}

// Result is a diff with the forward migration that turns base into head.
type Result struct {
	Summary   Summary  `json:"summary"`
	Changes   []Change `json:"changes"`
	SQL       string   `json:"sql"`
	Truncated bool     `json:"truncated"`
}

// Diff compares base with head: added means head has it and base does not.
// When either read was cut short, an object that looks absent may exist, so no removal is reported.
func Diff(base, head Snapshot) Result {
	d := differ{truncated: base.Truncated || head.Truncated, headEnums: map[string]bool{}}
	for _, e := range head.Enums {
		d.headEnums[key(e.Schema, e.Name)] = true
	}
	d.schemas(base.Schemas, head.Schemas)
	d.tables(base.Tables, head.Tables)
	d.views(base.Views, head.Views)
	d.sequences(base.Sequences, head.Sequences)
	d.enums(base.Enums, head.Enums)
	sort.SliceStable(d.changes, func(i, j int) bool {
		a, b := d.changes[i], d.changes[j]
		if a.Schema != b.Schema {
			return a.Schema < b.Schema
		}
		if a.Table != b.Table {
			return a.Table < b.Table
		}
		if a.Object != b.Object {
			return a.Object < b.Object
		}
		return a.Name < b.Name
	})
	r := Result{Changes: d.changes, Truncated: d.truncated}
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	for _, c := range r.Changes {
		switch c.Kind {
		case ChangeAdded:
			r.Summary.Added++
		case ChangeRemoved:
			r.Summary.Removed++
		default:
			r.Summary.Changed++
		}
	}
	r.SQL = renderSQL(d)
	return r
}

type differ struct {
	truncated                    bool
	changes                      []Change
	addedSchemas, removedSchemas []string
	// Objects the SQL needs beyond the change list.
	addedTables, removedTables []Table
	addedViews, removedViews   []View
	changedViews               []viewChange
	baseTables                 []Table
	addedSeqs, removedSeqs     []Sequence
	changedSeqs                []Sequence
	tableOps                   []tableOp
	addedEnums, removedEnums   []Enum
	changedEnums               []enumChange
	headEnums                  map[string]bool
}

type enumChange struct{ old, now Enum }

type viewChange struct{ old, now View }

type tableOp struct {
	schema, table string
	dropIndexes   []string
	addIndexes    []Index
	dropCons      []string
	dropFKs       []string
	addCons       []Constraint
	addCols       []Column
	dropCols      []string
	alterCols     []colAlter
}

type colAlter struct {
	name     string
	from, to Column
	// toEnum marks a new type that is an enum: Postgres has no automatic cast to one.
	toEnum bool
}

// unsupported is true when the column differs in a way the generator cannot express.
func (a colAlter) unsupported() bool { return a.from.Generated != a.to.Generated }

// widerTypes lists type changes that keep every stored value.
var widerTypes = map[string]map[string]bool{
	"smallint": {"integer": true, "bigint": true, "numeric": true},
	"integer":  {"bigint": true, "numeric": true, "double precision": true},
	"bigint":   {"numeric": true},
	"real":     {"double precision": true},
}

var varcharRe = regexp.MustCompile(`^character varying(?:\((\d+)\))?$`)

// mayLoseData is true unless the type change is known to keep every value.
func (a colAlter) mayLoseData() bool {
	from, to := a.from.Type, a.to.Type
	if a.unsupported() || from == to || widerTypes[from][to] {
		return false
	}
	f := varcharRe.FindStringSubmatch(from)
	if f == nil {
		return true
	}
	if to == "text" {
		return false
	}
	t := varcharRe.FindStringSubmatch(to)
	if t == nil {
		return true
	}
	if t[1] == "" {
		return false
	}
	oldLen, err1 := strconv.Atoi(f[1])
	newLen, err2 := strconv.Atoi(t[1])
	return err1 != nil || err2 != nil || newLen < oldLen
}

// key joins with NUL, which no Postgres name can hold, so "a.b"."c" and "a"."b.c" stay apart.
func key(schema, name string) string { return schema + "\x00" + name }

func (d *differ) add(c Change) { d.changes = append(d.changes, c) }

func (d *differ) tables(base, head []Table) {
	d.baseTables = base
	bm, hm := map[string]Table{}, map[string]Table{}
	for _, t := range base {
		bm[key(t.Schema, t.Name)] = t
	}
	for _, t := range head {
		hm[key(t.Schema, t.Name)] = t
	}
	for _, t := range head {
		old, ok := bm[key(t.Schema, t.Name)]
		if !ok {
			d.addedTables = append(d.addedTables, t)
			d.add(Change{Object: ObjectTable, Kind: ChangeAdded, Schema: t.Schema, Name: t.Name})
			continue
		}
		d.tableInner(old, t)
	}
	for _, t := range base {
		if _, ok := hm[key(t.Schema, t.Name)]; !ok && !d.truncated {
			d.removedTables = append(d.removedTables, t)
			d.add(Change{Object: ObjectTable, Kind: ChangeRemoved, Schema: t.Schema, Name: t.Name, DataLoss: true})
		}
	}
}

func (d *differ) tableInner(base, head Table) {
	op := tableOp{schema: head.Schema, table: head.Name}
	d.columns(&op, base, head)
	d.indexes(&op, base, head)
	d.constraints(&op, base, head)
	d.tableOps = append(d.tableOps, op)
}

func colSummary(c Column) string {
	s := c.Type
	if !c.Nullable {
		s += " not null"
	}
	if c.Generated != "" {
		s += " generated stored (" + c.Default + ")"
	} else if c.Default != "" {
		s += " default " + c.Default
	}
	switch c.Identity {
	case "a":
		s += " generated always as identity"
	case "d":
		s += " generated by default as identity"
	}
	return s
}

func (d *differ) columns(op *tableOp, base, head Table) {
	bm, hm := map[string]Column{}, map[string]Column{}
	for _, c := range base.Columns {
		bm[c.Name] = c
	}
	for _, c := range head.Columns {
		hm[c.Name] = c
	}
	for _, c := range head.Columns {
		old, ok := bm[c.Name]
		switch {
		case !ok:
			op.addCols = append(op.addCols, c)
			d.add(Change{Object: ObjectColumn, Kind: ChangeAdded, Schema: head.Schema, Table: head.Name, Name: c.Name, After: colSummary(c)})
		case old != c:
			alter := colAlter{name: c.Name, from: old, to: c, toEnum: d.headEnums[typeKey(c.Type)]}
			op.alterCols = append(op.alterCols, alter)
			d.add(Change{Object: ObjectColumn, Kind: ChangeChanged, Schema: head.Schema, Table: head.Name, Name: c.Name, Before: colSummary(old), After: colSummary(c), Unsupported: alter.unsupported(), DataLoss: alter.mayLoseData()})
		}
	}
	for _, c := range base.Columns {
		if _, ok := hm[c.Name]; !ok && !d.truncated {
			op.dropCols = append(op.dropCols, c.Name)
			d.add(Change{Object: ObjectColumn, Kind: ChangeRemoved, Schema: head.Schema, Table: head.Name, Name: c.Name, Before: colSummary(c), DataLoss: true})
		}
	}
}

func (d *differ) indexes(op *tableOp, base, head Table) {
	bm, hm := map[string]Index{}, map[string]Index{}
	for _, i := range base.Indexes {
		bm[i.Name] = i
	}
	for _, i := range head.Indexes {
		hm[i.Name] = i
	}
	for _, i := range head.Indexes {
		old, ok := bm[i.Name]
		switch {
		case !ok:
			op.addIndexes = append(op.addIndexes, i)
			d.add(Change{Object: ObjectIndex, Kind: ChangeAdded, Schema: head.Schema, Table: head.Name, Name: i.Name, After: i.Definition})
		case old.Definition != i.Definition:
			op.dropIndexes = append(op.dropIndexes, i.Name)
			op.addIndexes = append(op.addIndexes, i)
			d.add(Change{Object: ObjectIndex, Kind: ChangeChanged, Schema: head.Schema, Table: head.Name, Name: i.Name, Before: old.Definition, After: i.Definition})
		}
	}
	for _, i := range base.Indexes {
		if _, ok := hm[i.Name]; !ok && !d.truncated {
			op.dropIndexes = append(op.dropIndexes, i.Name)
			d.add(Change{Object: ObjectIndex, Kind: ChangeRemoved, Schema: head.Schema, Table: head.Name, Name: i.Name, Before: i.Definition})
		}
	}
}

func (d *differ) constraints(op *tableOp, base, head Table) {
	bm, hm := map[string]Constraint{}, map[string]Constraint{}
	for _, c := range base.Constraints {
		bm[c.Name] = c
	}
	for _, c := range head.Constraints {
		hm[c.Name] = c
	}
	for _, c := range head.Constraints {
		old, ok := bm[c.Name]
		switch {
		case !ok:
			op.addCons = append(op.addCons, c)
			d.add(Change{Object: ObjectConstraint, Kind: ChangeAdded, Schema: head.Schema, Table: head.Name, Name: c.Name, After: c.Definition})
		case old.Definition != c.Definition:
			op.dropConstraint(old)
			op.addCons = append(op.addCons, c)
			d.add(Change{Object: ObjectConstraint, Kind: ChangeChanged, Schema: head.Schema, Table: head.Name, Name: c.Name, Before: old.Definition, After: c.Definition})
		}
	}
	for _, c := range base.Constraints {
		if _, ok := hm[c.Name]; !ok && !d.truncated {
			op.dropConstraint(c)
			d.add(Change{Object: ObjectConstraint, Kind: ChangeRemoved, Schema: head.Schema, Table: head.Name, Name: c.Name, Before: c.Definition})
		}
	}
}

func (op *tableOp) dropConstraint(c Constraint) {
	if c.Type == "f" {
		op.dropFKs = append(op.dropFKs, c.Name)
		return
	}
	op.dropCons = append(op.dropCons, c.Name)
}

func (d *differ) views(base, head []View) {
	bm, hm := map[string]View{}, map[string]View{}
	for _, v := range base {
		bm[key(v.Schema, v.Name)] = v
	}
	for _, v := range head {
		hm[key(v.Schema, v.Name)] = v
	}
	for _, v := range head {
		old, ok := bm[key(v.Schema, v.Name)]
		switch {
		case !ok:
			d.addedViews = append(d.addedViews, v)
			d.add(Change{Object: ObjectView, Kind: ChangeAdded, Schema: v.Schema, Name: v.Name, After: v.Definition, AfterKind: viewKind(v)})
		case old != v:
			d.changedViews = append(d.changedViews, viewChange{old: old, now: v})
			d.add(Change{Object: ObjectView, Kind: ChangeChanged, Schema: v.Schema, Name: v.Name, Before: old.Definition, After: v.Definition, BeforeKind: viewKind(old), AfterKind: viewKind(v)})
		}
	}
	for _, v := range base {
		if _, ok := hm[key(v.Schema, v.Name)]; !ok && !d.truncated {
			d.removedViews = append(d.removedViews, v)
			d.add(Change{Object: ObjectView, Kind: ChangeRemoved, Schema: v.Schema, Name: v.Name, Before: v.Definition, BeforeKind: viewKind(v)})
		}
	}
}

func (d *differ) sequences(base, head []Sequence) {
	bm, hm := map[string]Sequence{}, map[string]Sequence{}
	for _, s := range base {
		bm[key(s.Schema, s.Name)] = s
	}
	for _, s := range head {
		hm[key(s.Schema, s.Name)] = s
	}
	for _, s := range head {
		old, ok := bm[key(s.Schema, s.Name)]
		switch {
		case !ok:
			d.addedSeqs = append(d.addedSeqs, s)
			d.add(Change{Object: ObjectSequence, Kind: ChangeAdded, Schema: s.Schema, Name: s.Name, After: seqSummary(s)})
		case old != s:
			d.changedSeqs = append(d.changedSeqs, s)
			d.add(Change{Object: ObjectSequence, Kind: ChangeChanged, Schema: s.Schema, Name: s.Name, Before: seqSummary(old), After: seqSummary(s)})
		}
	}
	for _, s := range base {
		if _, ok := hm[key(s.Schema, s.Name)]; !ok && !d.truncated {
			d.removedSeqs = append(d.removedSeqs, s)
			d.add(Change{Object: ObjectSequence, Kind: ChangeRemoved, Schema: s.Schema, Name: s.Name, Before: seqSummary(s)})
		}
	}
}

func (d *differ) enums(base, head []Enum) {
	bm, hm := map[string]Enum{}, map[string]Enum{}
	for _, e := range base {
		bm[key(e.Schema, e.Name)] = e
	}
	for _, e := range head {
		hm[key(e.Schema, e.Name)] = e
	}
	for _, e := range head {
		old, ok := bm[key(e.Schema, e.Name)]
		switch {
		case !ok:
			d.addedEnums = append(d.addedEnums, e)
			d.add(Change{Object: ObjectEnum, Kind: ChangeAdded, Schema: e.Schema, Name: e.Name, After: enumLabels(e)})
		case !slices.Equal(old.Labels, e.Labels):
			c := enumChange{old: old, now: e}
			d.changedEnums = append(d.changedEnums, c)
			d.add(Change{Object: ObjectEnum, Kind: ChangeChanged, Schema: e.Schema, Name: e.Name, Before: enumLabels(old), After: enumLabels(e), Unsupported: c.unsupported()})
		}
	}
	for _, e := range base {
		if _, ok := hm[key(e.Schema, e.Name)]; !ok && !d.truncated {
			d.removedEnums = append(d.removedEnums, e)
			d.add(Change{Object: ObjectEnum, Kind: ChangeRemoved, Schema: e.Schema, Name: e.Name, Before: enumLabels(e)})
		}
	}
}

// unsupported is true when a label was removed or moved: Postgres can only add labels.
func (c enumChange) unsupported() bool {
	i := 0
	for _, l := range c.now.Labels {
		if i < len(c.old.Labels) && c.old.Labels[i] == l {
			i++
		}
	}
	return i != len(c.old.Labels)
}

func (d *differ) schemas(base, head []string) {
	bm, hm := map[string]bool{}, map[string]bool{}
	for _, n := range base {
		bm[n] = true
	}
	for _, n := range head {
		hm[n] = true
	}
	for _, n := range head {
		if !bm[n] {
			d.addedSchemas = append(d.addedSchemas, n)
			d.add(Change{Object: ObjectSchema, Kind: ChangeAdded, Schema: n, Name: n})
		}
	}
	for _, n := range base {
		if !hm[n] && !d.truncated {
			d.removedSchemas = append(d.removedSchemas, n)
			d.add(Change{Object: ObjectSchema, Kind: ChangeRemoved, Schema: n, Name: n})
		}
	}
}
