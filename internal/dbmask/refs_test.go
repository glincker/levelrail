package dbmask

import (
	"strings"
	"testing"
)

func TestCheckRefs(t *testing.T) {
	refs := []foreignRef{{Schema: "public", Table: "orders", Column: "email", RefSchema: "public", RefTable: "users", RefColumn: "email"}}
	parent := Rule{Schema: "public", Table: "users", Column: "email", Transform: Hash}
	child := Rule{Schema: "public", Table: "orders", Column: "email", Transform: Hash}
	other := child
	other.Transform = Null
	if err := checkRefs([]Rule{parent}, refs); err == nil {
		t.Fatal("a referenced column without a rule on the referencing column must be refused")
	}
	if err := checkRefs([]Rule{parent, other}, refs); err == nil {
		t.Fatal("a different rule on the referencing column must be refused")
	}
	if err := checkRefs([]Rule{parent, child}, refs); err != nil {
		t.Fatal(err)
	}
	if err := checkRefs([]Rule{child}, refs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script([]Rule{parent}, "s", nil), "SET log_min_duration_statement = -1;") {
		t.Fatal("duration logging must be off in the mask session")
	}
}
