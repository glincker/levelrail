package backup

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAssertionGuardAndCompare(t *testing.T) {
	for _, q := range []string{"DELETE FROM t", "SELECT 1; DROP TABLE t", `SELECT 1 \! id`, "system ls", ""} {
		if CheckAssertion(store.DrillAssertion{Query: q, Op: AssertTrue}) == nil {
			t.Errorf("accepted %q", q)
		}
	}
	a := store.DrillAssertion{Query: "select count(*) from orders", Op: AssertAtLeast, Expected: "10"}
	if err := CheckAssertion(a); err != nil {
		t.Fatal(err)
	}
	if err := assertionHolds(a, "12\n"); err != nil {
		t.Fatal(err)
	}
	if err := assertionHolds(a, "7"); err == nil || strings.Contains(err.Error(), "7") {
		t.Fatalf("err = %v", err)
	}
}
