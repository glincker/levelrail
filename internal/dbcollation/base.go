// Package dbcollation finds Postgres indexes that no longer match the text sorting rules of the server's
// system library, and rebuilds them.
package dbcollation

import (
	"errors"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// ErrBaseChange refuses swapping a Postgres image between Alpine and Debian on the same data.
var ErrBaseChange = errors.New("switching a Postgres database between an Alpine and a Debian image in place is refused: the two sort text differently, so existing indexes can miss rows or accept duplicates. Restore a backup into a new database on the image you want")

// CheckBaseChange refuses a version change that swaps the C library under existing data.
func CheckBaseChange(engine, from, to string) error {
	// ref: dcd32d02ac29
	if engine == store.EnginePostgres && from != to && alpineTag(from) != alpineTag(to) {
		return ErrBaseChange
	}
	return nil
}

func alpineTag(version string) bool { return strings.Contains(strings.ToLower(version), "alpine") }
