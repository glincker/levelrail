package supplychain

import "testing"

func TestDiffReleasesLicenses(t *testing.T) {
	from := []Package{{Name: "a", Version: "1", License: "MIT"}}
	to := []Package{{Name: "a", Version: "2", License: "GPL-3.0"}, {Name: "b", Version: "1", License: "MIT"}}
	d := DiffReleases(from, to, 0)
	if len(d.Added) != 1 || d.Added[0].License != "MIT" {
		t.Fatalf("added = %+v", d.Added)
	}
	if len(d.Changed) != 1 || d.Changed[0].FromLicense != "MIT" || d.Changed[0].ToLicense != "GPL-3.0" {
		t.Fatalf("changed = %+v", d.Changed)
	}
	if len(d.NewLicenses) != 1 || d.NewLicenses[0] != "GPL-3.0" {
		t.Fatalf("new licenses = %v", d.NewLicenses)
	}
}
