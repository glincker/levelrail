package envnum

import (
	"math"
	"testing"
	"time"
)

type row[T comparable] struct {
	in                string
	plain, pos, nonNg T
}

func check[T comparable](t *testing.T, name, in string, fn func(string, T) T, def, want T) {
	t.Helper()
	if got := fn(in, def); got != want {
		t.Errorf("%s(%q) = %v, want %v", name, in, got, want)
	}
}

func TestInts(t *testing.T) {
	// "" covers both unset and empty.
	for _, r := range []row[int]{
		{in: "", plain: 7, pos: 7},
		{in: "x", plain: 7, pos: 7},
		{in: " 3", plain: 7, pos: 7},
		{in: "0", plain: 0, pos: 7},
		{in: "-3", plain: -3, pos: 7},
		{in: "3", plain: 3, pos: 3},
	} {
		check(t, "Int", r.in, Int, 7, r.plain)
		check(t, "IntPos", r.in, IntPos, 7, r.pos)
		check(t, "Int32", r.in, Int32, 7, r.plain)
		check(t, "Int64", r.in, Int64, 7, int64(r.plain))
		check(t, "Int64Pos", r.in, Int64Pos, 7, int64(r.pos))
	}
	check(t, "Int32", "2147483648", Int32, 7, 7)
	check(t, "Int64", "2147483648", Int64, 7, 2147483648)
}

func TestFloats(t *testing.T) {
	for _, r := range []row[float64]{
		{in: "", plain: 7, pos: 7, nonNg: 7},
		{in: "x", plain: 7, pos: 7, nonNg: 7},
		{in: "1e999", plain: 7, pos: 7, nonNg: 7},
		{in: "0", plain: 0, pos: 7, nonNg: 0},
		{in: "-1.5", plain: -1.5, pos: 7, nonNg: 7},
		{in: "1.5", plain: 1.5, pos: 1.5, nonNg: 1.5},
	} {
		check(t, "Float", r.in, Float, 7, r.plain)
		check(t, "FloatPos", r.in, FloatPos, 7, r.pos)
		check(t, "FloatNonNeg", r.in, FloatNonNeg, 7, r.nonNg)
	}
	if !math.IsNaN(Float("NaN", 7)) {
		t.Error("Float(NaN) should parse")
	}
	check(t, "FloatPos", "NaN", FloatPos, 7, 7)
	check(t, "FloatNonNeg", "NaN", FloatNonNeg, 7, 7)
}

func TestDurations(t *testing.T) {
	const def = time.Hour
	for _, r := range []row[time.Duration]{
		{in: "", plain: def, pos: def, nonNg: def},
		{in: "5", plain: def, pos: def, nonNg: def},
		{in: "0s", plain: 0, pos: def, nonNg: 0},
		{in: "-2s", plain: -2 * time.Second, pos: def, nonNg: def},
		{in: "2s", plain: 2 * time.Second, pos: 2 * time.Second, nonNg: 2 * time.Second},
	} {
		check(t, "Duration", r.in, Duration, def, r.plain)
		check(t, "DurationPos", r.in, DurationPos, def, r.pos)
		check(t, "DurationNonNeg", r.in, DurationNonNeg, def, r.nonNg)
	}
}
