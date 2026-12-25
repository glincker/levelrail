package main

import "testing"

func TestTablePathsAreCodeSpansAndParseBack(t *testing.T) {
	in := route{method: "PUT", path: "/api/v1/storage/defaults/{class}", ability: "AbilityWriteSensitive", handler: "h"}
	rows := table([]route{in})
	if want := "| PUT | `/api/v1/storage/defaults/{class}` | AbilityWriteSensitive | h |"; rows[2] != want {
		t.Fatalf("row = %q, want %q", rows[2], want)
	}
	_, _, existing := parseDocSections("## G\n" + rows[2])
	if !existing[in.key()] {
		t.Errorf("parsed keys = %v, want %q", existing, in.key())
	}
}
