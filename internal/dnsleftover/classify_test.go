package dnsleftover

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/dnszones"
)

func TestClassify(t *testing.T) {
	const here = "203.0.113.10"
	rec := func(name, typ, value string) dnszones.RecordSet {
		return dnszones.RecordSet{Name: name, Type: typ, Values: []string{value}}
	}
	records := []dnszones.RecordSet{
		rec("@", "A", here),
		rec("app", "A", here),
		rec("old", "A", here),
		rec("other", "A", "198.51.100.1"),
		rec("mx", "A", here),
		rec("*.apps", "A", here),
		rec("gone.apps", "A", here),
		rec("*.wild", "A", here),
		rec("x.under", "A", here),
		rec("broken", "CNAME", "nothing.example.com."),
		rec("tun", "CNAME", "abc.cfargotunnel.com."),
		rec("ext", "CNAME", "host.example.net."),
		rec("_proof", "A", here),
	}
	items := Classify(Input{
		Zone: "example.com", Records: records,
		Served:     []Use{{Kind: "app", Host: "app.example.com", App: "web"}, {Kind: "app", Host: "*.under.example.com"}, {Kind: "app", Host: "a.wild.example.com"}},
		Bases:      []string{"apps.example.com"},
		Referenced: map[string]bool{"mx.example.com": true},
		PublicIPs:  PublicAddresses([]string{here, "10.0.0.1"}),
	})
	want := map[string]string{
		"app": GroupInUse, "old": GroupUnserved, "other": GroupElsewhere, "mx": GroupInUse,
		"*.apps": GroupInUse, "gone.apps": GroupInUse, "*.wild": GroupInUse, "x.under": GroupInUse,
		"broken": GroupMissingTarget, "tun": GroupElsewhere, "ext": GroupElsewhere, "_proof": GroupElsewhere,
	}
	if len(items) != len(want) {
		t.Fatalf("items = %d, want %d: %+v", len(items), len(want), items)
	}
	for _, it := range items {
		if it.Group != want[it.Name] {
			t.Errorf("%s: group %s, want %s", it.Name, it.Group, want[it.Name])
		}
	}
}

func TestClassify_NoPublicAddressOffersNothing(t *testing.T) {
	items := Classify(Input{
		Zone:      "example.com",
		Records:   []dnszones.RecordSet{{Name: "old", Type: "A", Values: []string{"10.0.0.1"}}},
		PublicIPs: PublicAddresses([]string{"10.0.0.1", "127.0.0.1"}),
	})
	if len(items) != 1 || items[0].Deletable() || items[0].Reason != ReasonAddressUnknown {
		t.Fatalf("items = %+v", items)
	}
}

func TestClassify_MissingTargetIsNeverDeletable(t *testing.T) {
	items := Classify(Input{Zone: "example.com", Records: []dnszones.RecordSet{{Name: "lb", Type: "CNAME", Values: []string{"elb.example.com."}}}})
	if len(items) != 1 || items[0].Group != GroupMissingTarget || items[0].Deletable() {
		t.Fatalf("items = %+v", items)
	}
}

func TestTargets(t *testing.T) {
	tests := []struct {
		typ, value, want string
	}{
		{"CNAME", "origin", "origin.example.com"},
		{"ALIAS", "Origin.example.com.", "origin.example.com"},
		{"ANAME", "origin.example.com.", "origin.example.com"},
		{"HTTPS", "1 origin.example.com. alpn=h2", "origin.example.com"},
		{"SVCB", "1 origin alpn=h2", "origin.example.com"},
		{"DNAME", "old.example.com.", "*.old.example.com"},
		{"MX", "10 b\u00fccher.example.com.", "xn--bcher-kva.example.com"},
	}
	for _, tt := range tests {
		got := Targets(dnszones.RecordSet{Type: tt.typ, Values: []string{tt.value}}, "example.com")
		if !slices.Contains(got, tt.want) {
			t.Errorf("%s %q: targets %v, want %s", tt.typ, tt.value, got, tt.want)
		}
	}
}

func TestClassify_OutsideServedTargetIsNotHere(t *testing.T) {
	items := Classify(Input{
		Zone:      "example.com",
		Records:   []dnszones.RecordSet{{Name: "smtp", Type: "CNAME", Values: []string{"smtp.eu.mailgun.org."}}},
		Served:    []Use{{Kind: "settings", Host: "smtp.eu.mailgun.org"}},
		PublicIPs: PublicAddresses([]string{"203.0.113.10"}),
	})
	if len(items) != 1 || items[0].Deletable() {
		t.Fatalf("items = %+v", items)
	}
}

func TestClassify_ReleasedAddress(t *testing.T) {
	released := PublicAddresses([]string{"198.51.100.9"})
	tests := []struct {
		name   string
		values []string
		used   bool
		want   string
	}{
		{"released", []string{"198.51.100.9"}, false, GroupUnserved},
		{"mixed", []string{"198.51.100.9", "198.51.100.10"}, false, GroupElsewhere},
		{"served", []string{"198.51.100.9"}, true, GroupInUse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := Input{Zone: "example.com", Records: []dnszones.RecordSet{{Name: "old", Type: "A", Values: tt.values}}, ReleasedIPs: released}
			if tt.used {
				in.Served = []Use{{Kind: "app", Host: "old.example.com"}}
			}
			if items := Classify(in); len(items) != 1 || items[0].Group != tt.want {
				t.Fatalf("items = %+v, want %s", items, tt.want)
			}
		})
	}
}
