package policy

import (
	"strings"
	"testing"
)

func TestRefusedLicenses(t *testing.T) {
	refused := []string{"GPL-3.0", "AGPL-3.0"}
	for license, want := range map[string]bool{
		"GPL-3.0":                         true,
		"gpl-3.0-or-later":                true,
		"GPL-3.0+":                        true,
		"LGPL-3.0":                        false,
		"MIT OR GPL-3.0":                  false,
		"GPL-3.0 OR AGPL-3.0":             true,
		"MIT AND GPL-3.0-only":            true,
		"(MIT OR Apache-2.0) AND GPL-3.0": true,
		"GPL-3.0 WITH GCC-exception-3.1":  true,
		"":                                false,
		"GPL-3.0, MIT":                    true,
		"MIT/GPL-3.0":                     true,
		"MIT; GPL-3.0-only":               true,
		"MIT, Apache-2.0":                 false,
		"MIT OR GPL-3.0, Zlib":            false,
		"GPL-3.0 MIT":                     true,
		"MIT GPL-3.0":                     true,
		"MIT Apache-2.0":                  false,
		"MIT OR GPL-3.0 Zlib":             false,
		"(MIT OR Zlib) GPL-3.0":           true,
		"MIT) GPL-3.0":                    true,
		"GPL-3.0 WITH":                    true,
		"MIT GPL-3.0-only":                true,
	} {
		if got := licenseRefused(license, refused); got != want {
			t.Errorf("licenseRefused(%q) = %v, want %v", license, got, want)
		}
	}
}

func TestRefusedLicenseRule(t *testing.T) {
	set := Set{RuleRefusedLicenses: {Mode: ModeEnforce, Values: []string{"GPL-3.0"}}}
	bad := &LicenseState{Packages: []LicensedPackage{{Name: "readline", Version: "8.2", License: "GPL-3.0"}, {Name: "zlib", License: "Zlib"}}}
	vs := Evaluate(set, Subject{Licenses: bad})
	if len(vs) != 1 || vs[0].Code != CodeLicenseRefused || !vs[0].Blocks() || !strings.Contains(vs[0].Message, "readline@8.2 (GPL-3.0)") {
		t.Fatalf("violations = %+v", vs)
	}
	if vs := Evaluate(set, Subject{}); len(vs) != 0 {
		t.Fatalf("no package list must pass, got %+v", vs)
	}
	vs = Evaluate(set, Subject{Licenses: &LicenseState{Unreadable: true}})
	if len(vs) != 1 || vs[0].Code != CodeLicenseListUnreadable {
		t.Fatalf("unreadable list must fail closed, got %+v", vs)
	}
	vs = Evaluate(set, Subject{Licenses: &LicenseState{Missing: true}})
	if len(vs) != 1 || vs[0].Code != CodeLicenseListMissing || vs[0].Mode != ModeWarn || vs[0].Blocks() {
		t.Fatalf("missing list must warn without blocking, got %+v", vs)
	}
	if err := Validate(Set{RuleRefusedLicenses: {Mode: ModeWarn}}); err == nil {
		t.Fatal("a rule with no license must be rejected")
	}
}
