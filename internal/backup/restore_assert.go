package backup

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Comparisons a drill assertion can make against the query's single value.
const (
	AssertAtLeast = "at_least"
	AssertEquals  = "equals"
	AssertTrue    = "true"
)

const maxAssertQueryLength = 4000

// ErrAssertionRefused marks an assertion the read-only guard does not accept.
var ErrAssertionRefused = errors.New("backup: assertion refused")

// assertCmds take the query as $0, so no shell quoting touches it, in a read-only session.
var assertCmds = map[string]string{
	store.EnginePostgres: `PGOPTIONS="-c default_transaction_read_only=on" exec psql -X --no-password -U "$POSTGRES_USER" -d "$POSTGRES_USER" -v ON_ERROR_STOP=1 -tA -c "$0"`,
	store.EngineMySQL:    `export MYSQL_PWD="$MYSQL_ROOT_PASSWORD"; exec mysql -uroot -N -B --init-command="SET SESSION TRANSACTION READ ONLY" "$MYSQL_DATABASE" -e "$0"`,
	store.EngineMariaDB:  `export MYSQL_PWD="$MARIADB_ROOT_PASSWORD"; exec mariadb -uroot -N -B --init-command="SET SESSION TRANSACTION READ ONLY" "$MARIADB_DATABASE" -e "$0"`,
}

// AssertionEngineSupported reports whether drills of engine can run an assertion.
func AssertionEngineSupported(engine string) bool { return assertCmds[engine] != "" }

// CheckAssertion accepts one SELECT or WITH statement. Semicolons and backslashes are
// refused so no second statement or client meta command can follow it.
func CheckAssertion(a store.DrillAssertion) error {
	// ref: 9ebfcc23cb25
	q := strings.TrimSpace(a.Query)
	first := ""
	if f := strings.Fields(q); len(f) > 0 {
		first = strings.ToLower(f[0])
	}
	switch {
	case len(q) > maxAssertQueryLength:
		return fmt.Errorf("%w: the query is longer than %d characters", ErrAssertionRefused, maxAssertQueryLength)
	case first != "select" && first != "with":
		return fmt.Errorf("%w: the query must start with SELECT or WITH", ErrAssertionRefused)
	case strings.ContainsAny(q, ";\\\x00"):
		return fmt.Errorf("%w: use one statement without semicolons or backslashes", ErrAssertionRefused)
	}
	switch a.Op {
	case AssertTrue, AssertEquals:
		return nil
	case AssertAtLeast:
		if _, err := strconv.ParseFloat(a.Expected, 64); err != nil {
			return fmt.Errorf("%w: at_least needs a number", ErrAssertionRefused)
		}
		return nil
	}
	return fmt.Errorf("%w: op must be at_least, equals or true", ErrAssertionRefused)
}

// assertionHolds compares without ever putting the returned value in an error.
func assertionHolds(a store.DrillAssertion, out string) error {
	out = strings.TrimSpace(out)
	if strings.Contains(out, "\n") {
		return errors.New("the assertion query returned more than one row")
	}
	switch a.Op {
	case AssertTrue:
		if out == "t" || out == "1" || strings.EqualFold(out, "true") {
			return nil
		}
	case AssertEquals:
		if out == a.Expected {
			return nil
		}
	case AssertAtLeast:
		got, gerr := strconv.ParseFloat(out, 64)
		want, werr := strconv.ParseFloat(a.Expected, 64)
		if gerr == nil && werr == nil && got >= want {
			return nil
		}
	}
	return fmt.Errorf("the restored data does not satisfy the assertion (%s %s)", a.Op, a.Expected)
}

type drillAssertionReader interface {
	GetDrillAssertion(ctx context.Context, database string) (store.DrillAssertion, bool, error)
}

// runAssertion checks the database's own query against the restored scratch server.
func (r *DrillRunner) runAssertion(ctx context.Context, container, engine, database string) error {
	reader, ok := r.Store.(drillAssertionReader)
	if !ok || !AssertionEngineSupported(engine) {
		return nil
	}
	a, set, err := reader.GetDrillAssertion(ctx, database)
	if err != nil {
		return fmt.Errorf("load the drill assertion: %w", err)
	}
	if !set {
		return nil
	}
	if err := CheckAssertion(a); err != nil {
		return err
	}
	out, err := r.execOutput(ctx, container, []string{"sh", "-c", assertCmds[engine], a.Query})
	if err != nil {
		// The engine's message can quote restored values, so it is not kept.
		return errors.New("the assertion query failed against the restored copy")
	}
	return assertionHolds(a, out)
}
