package dbaccess

import (
	"errors"
	"strings"
	"testing"
)

func TestExtensionByName(t *testing.T) {
	exts := []Extension{{Name: "vector"}, {Name: "uuid-ossp"}, {Name: `we"ird`}}
	cases := []struct {
		name string
		want error
	}{
		{"vector", nil},
		{"uuid-ossp", nil},
		{"postgis", ErrExtensionUnknown},
		{`vector"; DROP TABLE x; --`, ErrExtensionName},
		{"", ErrExtensionName},
		{"vector cascade", ErrExtensionName},
		{strings.Repeat("a", 64), ErrExtensionName},
		{`we"ird`, ErrExtensionName},
	}
	for _, c := range cases {
		if _, err := extensionByName(exts, c.name); !errors.Is(err, c.want) {
			t.Errorf("%q = %v, want %v", c.name, err, c.want)
		}
	}
}

func TestExtensionSQLQuotesAndCascade(t *testing.T) {
	if got := enableExtensionSQL("uuid-ossp"); got != "CREATE EXTENSION IF NOT EXISTS \"uuid-ossp\";\n" {
		t.Errorf("enable = %q", got)
	}
	if got := disableExtensionSQL("vector", false); strings.Contains(got, "CASCADE") {
		t.Errorf("default drop cascades: %q", got)
	}
	if got := disableExtensionSQL("vector", true); got != "DROP EXTENSION \"vector\" CASCADE;\n" {
		t.Errorf("cascade = %q", got)
	}
}

func TestParseExtensions(t *testing.T) {
	exts, err := parseExtensions("vector,0.8.0,0.8.0,true,\"vector, type\"\npg_trgm,1.6,,false,trigram\n")
	if err != nil || len(exts) != 2 || !exts[0].Installed || exts[0].Comment != "vector, type" || exts[1].Installed {
		t.Fatalf("parse = %+v %v", exts, err)
	}
}
