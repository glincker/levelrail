package main

import (
	"bufio"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func TestPagerWantedAndFlag(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	ci := func(k string) (string, bool) { return "1", k == "CI" }
	if !pagerWanted([]string{"apps", "list"}, false, true, none) {
		t.Error("tty list should page")
	}
	cases := map[string]bool{
		"piped":  pagerWanted([]string{"apps", "list"}, false, false, none),
		"ci":     pagerWanted([]string{"apps", "list"}, false, true, ci),
		"flag":   pagerWanted([]string{"apps", "list"}, true, true, none),
		"follow": pagerWanted([]string{"apps", "logs", "-f"}, false, true, none),
		"exec":   pagerWanted([]string{"exec", "x"}, false, true, none),
	}
	for name, got := range cases {
		if got {
			t.Errorf("%s should not page", name)
		}
	}
	rest, set := extractNoPagerFlag([]string{"apps", "--no-pager", "list"})
	if !set || !reflect.DeepEqual(rest, []string{"apps", "list"}) {
		t.Errorf("rest=%v set=%v", rest, set)
	}
	if got := pagerCommand("lrtest-nopager", func(string) (string, bool) { return "", false }); !reflect.DeepEqual(got, []string{"less", "-FRX"}) {
		t.Errorf("default pager = %v", got)
	}
	if got := pagerCommand("lrtest-nopager", func(k string) (string, bool) { return "off", k == "PAGER" }); got != nil {
		t.Errorf("off pager = %v", got)
	}
}

func TestNoVMCommandIsPaged(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	verbs := []string{"lima"}
	for verb := range clitree.Tree["vm"].Subs {
		verbs = append(verbs, verb)
	}
	for _, verb := range verbs {
		if pagerWanted([]string{"vm", verb}, false, true, none) {
			t.Errorf("vm %s is behind the pager, so its questions would show before what they ask about", verb)
		}
	}
}

func TestAskingReleasesThePager(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	p := &lazyPager{dst: f, argv: []string{"cat"}, maxRows: 100}
	activePager = p
	t.Cleanup(func() { activePager = nil })
	_, _ = p.Write([]byte("This file changes:\n"))
	askYes(bufio.NewReader(strings.NewReader("n\n")), io.Discard, "Apply?")
	got, err := os.ReadFile(f.Name())
	if err != nil || string(got) != "This file changes:\n" {
		t.Fatalf("held back: %q %v", got, err)
	}
}
