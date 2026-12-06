package supplychain

import (
	"reflect"
	"testing"
)

func TestDiffPackagesListsAddedRemovedChanged(t *testing.T) {
	from := []Package{{Name: "openssl", Version: "3.0.1", Type: "deb"}, {Name: "curl", Version: "8.0", Type: "deb"}, {Name: "left-pad", Version: "1.0.0", Type: "npm"}}
	to := []Package{{Name: "OpenSSL", Version: "3.0.2", Type: "deb"}, {Name: "curl", Version: "8.0", Type: "deb"}, {Name: "zlib", Version: "1.3", Type: "deb"}}
	d := DiffPackages(from, to, 0)
	if !reflect.DeepEqual(d.Added, []Package{{Name: "zlib", Version: "1.3", Type: "deb"}}) {
		t.Fatalf("added = %+v", d.Added)
	}
	if !reflect.DeepEqual(d.Removed, []Package{{Name: "left-pad", Version: "1.0.0", Type: "npm"}}) {
		t.Fatalf("removed = %+v", d.Removed)
	}
	if !reflect.DeepEqual(d.Changed, []PackageChange{{Name: "OpenSSL", Type: "deb", From: "3.0.1", To: "3.0.2"}}) {
		t.Fatalf("changed = %+v", d.Changed)
	}
	if d.Truncated {
		t.Fatal("truncated without a limit")
	}
}

func TestDiffPackagesCutsLongListsAndSaysSo(t *testing.T) {
	var to []Package
	for _, n := range []string{"a", "b", "c", "d"} {
		to = append(to, Package{Name: n, Version: "1"})
	}
	d := DiffPackages(nil, to, 2)
	if len(d.Added) != 2 || !d.Truncated || d.Added[0].Name != "a" {
		t.Fatalf("diff = %+v", d)
	}
	if empty := DiffPackages(nil, nil, 5); empty.Added == nil || empty.Removed == nil || empty.Changed == nil {
		t.Fatal("empty lists must be [] not null")
	}
}
