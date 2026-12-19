package version

import (
	"reflect"
	"testing"
)

func TestUpgradePathEmbeddedRule(t *testing.T) {
	r, err := EmbeddedUpgradePathRule()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parseSemver(r.MinFrom); err != nil {
		t.Fatalf("min_from: %v", err)
	}
}

func TestUpgradePathResolve(t *testing.T) {
	rule := UpgradePathRule{MinFrom: "v1.2.0", Stops: []string{"v1.6.0", "v1.4.0"}}
	cases := []struct {
		name, from, to string
		status         PathStatus
		chain          []string
	}{
		{"direct", "1.5.0", "1.5.3", PathDirect, []string{"1.5.3"}},
		{"v prefix mixed", "v1.2.0", "1.3.0", PathDirect, []string{"1.3.0"}},
		{"needs one stop", "v1.3.0", "v1.5.0", PathNeedsStop, []string{"v1.4.0", "v1.5.0"}},
		{"needs two stops sorted", "v1.2.0", "v1.8.0", PathNeedsStop, []string{"v1.4.0", "v1.6.0", "v1.8.0"}},
		{"from on stop is not repeated", "v1.4.0", "v1.8.0", PathNeedsStop, []string{"v1.6.0", "v1.8.0"}},
		{"target is a stop", "v1.3.0", "v1.4.0", PathDirect, []string{"v1.4.0"}},
		{"too old", "v1.1.9", "v1.8.0", PathUnsupported, nil},
		{"numeric not lexical", "v1.10.0", "v1.11.0", PathDirect, []string{"v1.11.0"}},
		{"same version", "v1.6.0", "v1.6.0", PathDirect, nil},
		{"downgrade", "v1.8.0", "v1.6.0", PathDirect, nil},
		{"prerelease below release", "v1.3.0", "v1.4.0-rc1", PathDirect, []string{"v1.4.0-rc1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ResolveUpgradePath(rule, c.from, c.to)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != c.status {
				t.Fatalf("status %s want %s", got.Status, c.status)
			}
			if c.chain != nil && !reflect.DeepEqual(got.Chain, c.chain) {
				t.Fatalf("chain %v want %v", got.Chain, c.chain)
			}
			if c.status == PathNeedsStop && got.NextStop != c.chain[0] {
				t.Fatalf("next stop %q", got.NextStop)
			}
		})
	}
}

func TestUpgradePathStopOlderThanMinFrom(t *testing.T) {
	rule := UpgradePathRule{MinFrom: "v1.2.0", Stops: []string{"v1.0.0"}}
	got, err := ResolveUpgradePath(rule, "v1.0.0", "v1.3.0")
	if err != nil || got.Status != PathDirect {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestUpgradePathInvalidInput(t *testing.T) {
	rule := UpgradePathRule{MinFrom: "v1.0.0"}
	for _, bad := range []string{"", "dev", "1.2", "1.x.0"} {
		if _, err := ResolveUpgradePath(rule, bad, "v1.1.0"); err == nil {
			t.Fatalf("from %q accepted", bad)
		}
		if _, err := ResolveUpgradePath(rule, "v1.0.0", bad); err == nil {
			t.Fatalf("to %q accepted", bad)
		}
	}
	if _, err := ResolveUpgradePath(UpgradePathRule{MinFrom: "x"}, "v1.0.0", "v1.1.0"); err == nil {
		t.Fatal("bad min_from accepted")
	}
}

func TestUpgradePathDevBuilds(t *testing.T) {
	rule := UpgradePathRule{MinFrom: "v0.7.0", Stops: []string{"v1.0.0"}}
	pseudo := "v0.0.0-20261219012854-022e6011ede5"
	cases := []struct {
		name, from, to string
		status         PathStatus
		wantErr        bool
	}{
		{"identical pseudo", pseudo, pseudo, PathDirect, false},
		{"pseudo to release", pseudo, "v1.8.0", PathDirect, false},
		{"release to pseudo", "v1.8.0", pseudo, PathDirect, false},
		{"rc zero", "v0.0.0-rc.1", "v1.8.0", PathDirect, false},
		{"dirty from", "v1.2.0+dirty", "v1.8.0", PathDirect, false},
		{"dirty to", "v1.2.0", "v1.8.0-dirty", PathDirect, false},
		{"dev vs release errors", "dev", "v1.8.0", "", true},
		{"empty vs release errors", "", "v1.8.0", "", true},
		{"identical dev", "dev", "dev", PathDirect, false},
		{"real too old still refused", "v0.5.0", "v1.0.0", PathUnsupported, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ResolveUpgradePath(rule, c.from, c.to)
			if (err != nil) != c.wantErr {
				t.Fatalf("err %v wantErr %v", err, c.wantErr)
			}
			if !c.wantErr && got.Status != c.status {
				t.Fatalf("status %s want %s", got.Status, c.status)
			}
		})
	}
}
