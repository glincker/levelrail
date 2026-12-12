package startorder

import (
	"errors"
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	for _, bad := range []string{"", "web", "app:", "volume:x", "app:a b"} {
		if _, err := Parse(bad); !errors.Is(err, ErrBadRef) {
			t.Errorf("Parse(%q) = %v, want ErrBadRef", bad, err)
		}
	}
	got, err := ParseAll([]string{"database:db", "app:api", "database:db"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []Ref{Database("db"), App("api")}; !reflect.DeepEqual(got, want) {
		t.Errorf("ParseAll = %v, want %v", got, want)
	}
}

func TestCycleAndLevels(t *testing.T) {
	g := Graph{App("web"): {App("api")}, App("api"): {Database("db")}}
	if err := g.CycleFrom(App("web")); err != nil {
		t.Fatalf("acyclic graph: %v", err)
	}
	want := [][]Ref{{Database("db")}, {App("api")}, {App("web")}}
	if got := g.StartLevels([]Ref{App("web"), Database("db"), App("api")}); !reflect.DeepEqual(got, want) {
		t.Errorf("StartLevels = %v, want %v", got, want)
	}
	g[Database("db")] = []Ref{App("web")}
	if err := g.CycleFrom(App("web")); !errors.Is(err, ErrCycle) {
		t.Errorf("cycle = %v, want ErrCycle", err)
	}
	if got := g.StartLevels([]Ref{App("web"), App("api"), Database("db")}); len(got) != 1 {
		t.Errorf("cyclic levels = %v, want one level", got)
	}
}
