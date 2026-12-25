package secretreuse

import (
	"strings"
	"testing"
)

const testValue = "sk_live_4f8a2c9b7d1e"

func TestComparable(t *testing.T) {
	for value, want := range map[string]bool{
		testValue:              true,
		"short":                false,
		"postgres":             false,
		"MySecretPassword":     false,
		"aaaaaaaaaaaaaaaa":     false,
		"                    ": false,
		"":                     false,
	} {
		if got := Comparable(value, 8); got != want {
			t.Errorf("Comparable(%q) = %v, want %v", value, got, want)
		}
	}
	if Comparable(testValue, len(testValue)+1) {
		t.Error("the minimum length is ignored")
	}
}

func TestGroups(t *testing.T) {
	g, err := New(8)
	if err != nil {
		t.Fatal(err)
	}
	add := func(m Member, v string) { g.Add(m, v) }
	add(Member{App: "web", Key: "STRIPE_KEY"}, testValue)
	add(Member{App: "api", Key: "STRIPE_KEY"}, testValue)
	// One app holding a value twice is not reuse across apps.
	add(Member{App: "solo", Key: "A"}, "only-in-one-app-1")
	add(Member{App: "solo", Key: "B"}, "only-in-one-app-1")
	// The rest of a half finished move: one copy next to the shared secret.
	add(Member{App: "late", Key: "MAIL_KEY"}, "mail-key-shared-9")
	add(Member{Scope: "project:p1", Key: "MAIL_KEY"}, "mail-key-shared-9")
	// A shared secret under another name does not make one copy a group.
	add(Member{App: "other", Key: "FOO"}, "value-under-two-names")
	add(Member{Scope: "project:p1", Key: "BAR"}, "value-under-two-names")

	groups := g.Groups()
	if len(groups) != 2 {
		t.Fatalf("groups = %+v, want 2", groups)
	}
	for _, members := range groups {
		if id := ID(members); !strings.HasPrefix(id, idPrefix) || len(id) != len(idPrefix)+idHexSize {
			t.Errorf("id = %q", id)
		}
	}
}

// Same members, other value, other key: the id must not tell them apart.
func TestIDDoesNotDependOnTheValue(t *testing.T) {
	id := func(value string) string {
		g, err := New(8)
		if err != nil {
			t.Fatal(err)
		}
		g.Add(Member{App: "web", Key: "K"}, value)
		g.Add(Member{App: "api", Key: "K"}, value)
		return ID(g.Groups()[0])
	}
	if a, b := id(testValue), id("another-long-value"); a != b {
		t.Errorf("ids differ by value: %s %s", a, b)
	}
}
