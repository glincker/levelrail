package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestUncoveredRoutesRatchet fails when the uncovered route count grows past
// the number in ratchet.txt; lower the number when the count shrinks.
func TestUncoveredRoutesRatchet(t *testing.T) {
	gaps, _, err := Uncovered("../..")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("ratchet.txt")
	if err != nil {
		t.Fatal(err)
	}
	limit, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if len(gaps) > limit {
		t.Fatalf("%d API routes have no CLI verb, ratchet allows %d: add a CLI verb for the new route", len(gaps), limit)
	}
}

func TestCoveredMatching(t *testing.T) {
	lits := []string{"/api/v1/apps/{}/alerts", "/api/v1/nodes/"}
	if !covered("/api/v1/apps/{name}/alerts", lits) || !covered("/api/v1/nodes/{id}", lits) {
		t.Fatal("expected both routes covered")
	}
	if covered("/api/v1/apps/{name}/logs", lits) {
		t.Fatal("logs route must not be covered")
	}
	if covered("/api/v1/apps/{name}/logs", []string{"/api/v1/apps/{}/{}"}) {
		t.Fatal("an unknown segment must not cover a fixed one")
	}
}

// Routes the CLI reaches only through helpers must count as covered.
func TestCliPathLiteralsFollowHelpers(t *testing.T) {
	root := t.TempDir()
	write := func(rel, src string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/apiclient/c.go", `package apiclient
const base = "/api/v1/apps/"
func appPath(name string, parts ...string) string {
	p := base + PathEscape(name)
	for _, s := range parts {
		p += "/" + PathEscape(s)
	}
	return p
}
func (c *Client) History(name string) { c.do(appPath(name, "sleep", "history")) }
`)
	write("cmd/levelrail-cli/m.go", `package main
func get(c *Client, leaf string) { c.do("/api/v1/nodes/" + leaf) }
func run(c *Client, name string) {
	c.History(name)
	get(c, "moves")
}
`)
	lits, err := cliPathLiterals(filepath.Join(root, "cmd/levelrail-cli"))
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/api/v1/apps/{name}/sleep/history", "/api/v1/nodes/moves"} {
		if !covered(route, lits) {
			t.Errorf("%s not covered by %v", route, lits)
		}
	}
	if covered("/api/v1/apps/{name}/badge", lits) {
		t.Errorf("badge must stay uncovered, literals %v", lits)
	}
}

func TestKnownCallsAreNotGaps(t *testing.T) {
	gaps, _, err := Uncovered("../..")
	if err != nil {
		t.Fatal(err)
	}
	called := map[string]bool{
		"/api/v1/apps/{name}/autoscale/history":         true,
		"/api/v1/apps/{name}/sleep/history":             true,
		"/api/v1/apps/{name}/scheduled-tasks/{id}/runs": true,
		"/api/v1/apps/{name}/env/revisions/diff":        true,
	}
	for _, g := range gaps {
		if called[g.Path] {
			t.Errorf("%s %s is called by the CLI but listed as a gap", g.Method, g.Path)
		}
	}
}
