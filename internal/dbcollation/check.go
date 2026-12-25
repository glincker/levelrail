package dbcollation

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"
)

// States of one database and of the whole server.
const (
	StateOK         = "ok"
	StateChanged    = "changed"
	StateUnknown    = "unknown"
	StateUnreadable = "unreadable"
)

// Reasons behind a state, stable for translation.
const (
	ReasonVersionDiffers = "version_differs"
	ReasonLibraryGone    = "library_differs"
	ReasonNamedCollation = "named_collation"
	ReasonNoVersion      = "no_version"
	ReasonNoConnections  = "no_connections"
	ReasonFailed         = "read_failed"
	ReasonTooOld         = "too_old"
)

// Index is one index whose order depends on the system library.
type Index struct {
	OID        int64  `json:"oid"`
	File       int64  `json:"file"`
	TableOID   int64  `json:"table_oid"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	Name       string `json:"index"`
	Columns    string `json:"columns"`
	Constraint string `json:"constraint"`
	Bytes      int64  `json:"bytes"`
	Unique     bool   `json:"unique"`
	// Exclusion indexes cannot be rebuilt online.
	Exclusion    bool     `json:"exclusion"`
	Definition   string   `json:"definition"`
	NullsEqual   bool     `json:"nulls_equal"`
	PlainColumns []string `json:"plain_columns"`
	Default      bool     `json:"default"`
	Stale        bool     `json:"stale"`
	StaleNull    bool     `json:"stale_null"`
}

// key changes with every rebuild, so it proves one happened.
func (i Index) key() string { return fmt.Sprintf("%d:%d", i.OID, i.File) }

// RebuiltKey names a finished index. Copied databases share ids, so the database is part of it.
func RebuiltKey(database, index string) string { return database + "/" + index }

// InvalidIndex is an index Postgres does not use. Leftover marks the unfinished copy of a working index.
type InvalidIndex struct {
	OID      int64  `json:"oid"`
	Schema   string `json:"schema"`
	Table    string `json:"table"`
	Name     string `json:"index"`
	Leftover bool   `json:"leftover"`
}

// Partition is a table split by ranges of text. Plain means its rows can be checked safely.
type Partition struct {
	OID    int64  `json:"oid"`
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Plain  bool   `json:"plain"`
	// Stale and StaleNull are about a collation named in the table, like on an index.
	Stale     bool `json:"stale"`
	StaleNull bool `json:"stale_null"`
}

// Extension is installed in another version than the image ships.
type Extension struct {
	Name      string `json:"name"`
	Installed string `json:"installed"`
	Available string `json:"available"`
}

// facts is what one database answers.
type facts struct {
	Recorded   string         `json:"recorded"`
	Actual     string         `json:"actual"`
	Libc       string         `json:"libc"`
	ICU        string         `json:"icu"`
	Sorted     bool           `json:"sorted"`
	Marker     string         `json:"marker"`
	Indexes    []Index        `json:"indexes"`
	Invalid    []InvalidIndex `json:"invalid"`
	Partitions []Partition    `json:"partitions"`
	Extensions []Extension    `json:"extensions"`
}

type serverFacts struct {
	Major int  `json:"major"`
	Patch int  `json:"patch"`
	Musl  bool `json:"musl"`
	// Glibc is what the container says. Postgres only knows it through a collation of the database's encoding.
	Glibc      string `json:"-"`
	Replica    bool   `json:"replica"`
	Standbys   int    `json:"standbys"`
	Copying    int    `json:"copying"`
	Rebuilding bool   `json:"rebuilding"`
	Databases  []struct {
		Name    string `json:"name"`
		Connect bool   `json:"connect"`
	} `json:"databases"`
}

// Database is the verdict on one database of the server.
type Database struct {
	Name     string
	State    string
	Reason   string
	Recorded string
	Actual   string
	// Indexes are the ones to rebuild.
	Indexes    []Index
	Invalid    []InvalidIndex
	Partitions []Partition
	Extensions []Extension

	library string
	facts   facts
}

// Report is the verdict on one server.
type Report struct {
	Major      int
	Patch      int
	Library    string
	Replica    bool
	Standbys   int
	Copying    bool
	Rebuilding bool
	FreeBytes  int64
	Databases  []Database

	glibc string
}

// Check reads every database of the server and changes nothing. rebuilt holds the indexes an earlier,
// stopped run already finished in this same container.
func Check(ctx context.Context, s Server, rebuilt map[string]bool) (Report, error) {
	// ref: e1ef3bb342b1
	sf, err := readJSON[serverFacts](ctx, s, s.user, serverSQL)
	if err != nil {
		return Report{}, fmt.Errorf("read the server: %w", err)
	}
	if !sf.Musl {
		if sf.Glibc, err = s.glibc(ctx); err != nil {
			return Report{}, err
		}
	}
	rep := Report{glibc: sf.Glibc, Major: sf.Major, Patch: sf.Patch, Replica: sf.Replica, Standbys: sf.Standbys, Copying: sf.Copying > 0, Rebuilding: sf.Rebuilding}
	if rep.FreeBytes, err = s.freeBytes(ctx); err != nil {
		return Report{}, err
	}
	for _, d := range sf.Databases {
		if !d.Connect || sf.Major < MinMajor {
			reason := ReasonNoConnections
			if d.Connect {
				reason = ReasonTooOld
			}
			rep.Databases = append(rep.Databases, Database{Name: d.Name, State: StateUnreadable, Reason: reason})
			continue
		}
		db, err := readDatabase(ctx, s, sf, d.Name, rebuilt)
		if err != nil {
			if ctx.Err() != nil {
				return Report{}, fmt.Errorf("read database: %w", ctx.Err())
			}
			db = Database{Name: d.Name, State: StateUnreadable, Reason: ReasonFailed}
		}
		if rep.Library == "" {
			rep.Library = db.library
		}
		rep.Databases = append(rep.Databases, db)
	}
	return rep, nil
}

func readDatabase(ctx context.Context, s Server, sf serverFacts, name string, rebuilt map[string]bool) (Database, error) {
	f, err := readJSON[facts](ctx, s, name, databaseSQL(sf.Major))
	if err != nil {
		return Database{}, fmt.Errorf("read database: %w", err)
	}
	return judge(name, sf, f, rebuilt), nil
}

// library names the running system library, "" when the server does not say.
func library(sf serverFacts, f facts) string {
	lib, version := "", cmp.Or(f.Libc, sf.Glibc)
	switch {
	case sf.Musl:
		lib = "musl"
	case version != "":
		lib = "glibc " + version
	default:
		return ""
	}
	if f.ICU != "" {
		lib += ", icu " + f.ICU
	}
	return lib
}

func judge(name string, sf serverFacts, f facts, rebuilt map[string]bool) Database {
	d := Database{Name: name, State: StateOK, Recorded: f.Recorded, Actual: f.Actual, Invalid: f.Invalid,
		Partitions: f.Partitions, Extensions: f.Extensions, library: library(sf, f), facts: f}
	marked := f.Marker != "" && f.Marker == d.library
	bothKnown := f.Recorded != "" && f.Actual != ""
	switch {
	case bothKnown && f.Recorded != f.Actual && (!marked || sf.Major >= 15) && f.Sorted:
		d.State, d.Reason = StateChanged, ReasonVersionDiffers
	case f.Marker != "" && !marked:
		d.State, d.Reason = StateChanged, ReasonLibraryGone
	case marked || !f.Sorted:
	case f.Recorded != "" && f.Actual == "":
		d.State, d.Reason = StateChanged, ReasonLibraryGone
	case sf.Major >= 15 && f.Recorded == "" && f.Actual != "":
		// Made where no version can be recorded, which is another library than this one.
		d.State, d.Reason = StateChanged, ReasonLibraryGone
	case !bothKnown || sf.Major < 15:
		d.State, d.Reason = StateUnknown, ReasonNoVersion
	}
	wholeLibrary := d.State != StateOK
	if !wholeLibrary && slices.ContainsFunc(f.Partitions, func(p Partition) bool { return p.Stale || (p.StaleNull && !marked) }) {
		d.State, d.Reason = StateChanged, ReasonNamedCollation
	}
	for _, i := range f.Indexes {
		named := i.Stale || (i.StaleNull && !marked)
		// The state comes first: a finished index still leaves its collation's version to accept.
		if named && d.State == StateOK {
			d.State, d.Reason = StateChanged, ReasonNamedCollation
		}
		if rebuilt[RebuiltKey(name, i.key())] || (!named && (!wholeLibrary || !i.Default)) {
			continue
		}
		d.Indexes = append(d.Indexes, i)
	}
	return d
}

// State is the worst state of all databases.
func (r Report) State() string {
	state := StateOK
	for _, d := range r.Databases {
		switch d.State {
		case StateChanged:
			return StateChanged
		case StateUnknown, StateUnreadable:
			state = StateUnknown
		}
	}
	return state
}

// DamagesOnline is true for the Postgres 14 patch versions that can leave rows out of an index rebuilt in use.
func (r Report) DamagesOnline() bool { return r.Major == 14 && r.Patch < 4 }

// Totals counts the indexes to rebuild, their size and the largest one.
func (r Report) Totals() (count int, bytes, largest int64) {
	for _, d := range r.Databases {
		for _, i := range d.Indexes {
			count++
			bytes += i.Bytes
			largest = max(largest, i.Bytes)
		}
	}
	return count, bytes, largest
}

// Hash binds a confirmation to what was shown. Sizes move all the time, so they are left out.
func (r Report) Hash(bound ...string) string {
	type entry struct{ Database, State, Recorded, Actual, Marker, Schema, Table, Index, Definition, Kind string }
	list := []entry{{Database: r.Library, Kind: fmt.Sprint(r.Major)}}
	for _, d := range r.Databases {
		list = append(list, entry{Database: d.Name, State: d.State, Recorded: d.Recorded, Actual: d.Actual, Marker: d.facts.Marker})
		for _, i := range d.Indexes {
			list = append(list, entry{Database: d.Name, Schema: i.Schema, Table: i.Table, Index: i.Name, Definition: i.Definition, Kind: "rebuild"})
		}
		for _, i := range d.Invalid {
			list = append(list, entry{Database: d.Name, Schema: i.Schema, Table: i.Table, Index: i.Name, Kind: fmt.Sprint("invalid ", i.Leftover)})
		}
	}
	raw, _ := json.Marshal(struct {
		Bound []string
		List  []entry
	}{bound, list})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Note is one sentence for an upgrade record, "" when nothing needs doing.
func Note(ctx context.Context, exec Exec, container, name string, readLimit time.Duration) (string, error) {
	s, err := Open(ctx, exec, container, readLimit)
	if err != nil {
		return "", err
	}
	rep, err := Check(ctx, s, nil)
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(rep.Databases, func(d Database) bool { return d.Reason == ReasonFailed }) {
		return "", errors.New("not every database could be read")
	}
	n, _, _ := rep.Totals()
	if rep.State() != StateChanged || n == 0 {
		return "", nil
	}
	return fmt.Sprintf("the new image sorts text differently, %d indexes may be out of order: rebuild them on the Extensions page or with \"databases collation fix %s\"", n, name), nil
}
