package dbviewer

// Watch rules for a saved query: which statements may be watched, how the first cell is read and when a
// condition holds. Running the query stays with the API.

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Conditions on the first cell of the first row.
const (
	WatchAbove   = "above"
	WatchBelow   = "below"
	WatchEquals  = "equals"
	WatchChanges = "changes"
)

// Errors a caller maps to a 400 or to the watch's error state.
var (
	ErrWatchNotReadOnly  = errors.New("only a read only SELECT can be watched")
	ErrWatchBadCondition = errors.New("condition must be above, below, equals or changes")
	ErrWatchNoValue      = errors.New("the query returned no rows")
	ErrWatchNotNumber    = errors.New("the first cell is not a number")
)

// WatchValidCondition reports whether c is one of the four conditions.
func WatchValidCondition(c string) bool {
	// ref: ade72460a843
	// ref: 793e8db8b1d5
	switch c {
	case WatchAbove, WatchBelow, WatchEquals, WatchChanges:
		return true
	}
	return false
}

// WatchCheckReadOnly refuses anything the console would not run as a plain read: writes, SHOW, EXPLAIN and
// multi statement text. It uses the same guard as the console, so a watch is never wider than a read.
func WatchCheckReadOnly(d Dialect, sql string) (Statement, error) {
	st, err := Check(d, sql, false)
	if err != nil {
		return Statement{}, fmt.Errorf("%w: %s", ErrWatchNotReadOnly, err.Error())
	}
	if st.Kind != KindQuery {
		return Statement{}, ErrWatchNotReadOnly
	}
	return st, nil
}

// WatchFirstCell reads the first cell of the first row as a number. A NULL, an empty result or text is an
// error, never a condition outcome, so a broken query cannot fire or clear an alert.
func WatchFirstCell(res Result) (float64, error) {
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return 0, ErrWatchNoValue
	}
	cell := res.Rows[0][0]
	if cell == nil {
		return 0, ErrWatchNotNumber
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(*cell), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, ErrWatchNotNumber
	}
	return v, nil
}

// WatchHolds reports whether the condition is met. changes needs a previous value, so the first run never fires it.
func WatchHolds(condition string, threshold, value float64, prev *float64) bool {
	switch condition {
	case WatchAbove:
		return value > threshold
	case WatchBelow:
		return value < threshold
	case WatchEquals:
		return value == threshold
	case WatchChanges:
		return prev != nil && value != *prev
	}
	return false
}
