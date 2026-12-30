package main

import (
	"os"
	"strings"
	"testing"
)

func TestStreamingCommandsAreNotPaged(t *testing.T) {
	none := func(string) (string, bool) { return "", false }
	cases := [][]string{{"dev"}, {"dev", "status"}}
	for verb := range pagerStreamVerbs {
		cases = append(cases, []string{verb})
	}
	for pair := range pagerStreamPairs {
		cases = append(cases, strings.Fields(pair))
	}
	for _, args := range cases {
		if pagerWanted(args, false, true, none) {
			t.Errorf("%v is held back by the pager", args)
		}
	}
	if !pagerWanted([]string{"apps", "list"}, false, true, none) {
		t.Error("a long list should still page")
	}
}

func TestPagerCountsAsATerminal(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	less := &lazyPager{dst: f, argv: []string{"less", "-FRX"}, maxRows: 10}
	other := &lazyPager{dst: f, argv: []string{"more"}, maxRows: 10}
	if !stdoutIsTerminal(less) || !less.showsColor() || other.showsColor() {
		t.Fatal("the pager stands for the terminal, and only one known to draw color gets it")
	}
	other.release()
	if !other.showsColor() {
		t.Fatal("after release output goes straight to the terminal")
	}
}

func TestPagerThatCannotStartLosesNothing(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	p := &lazyPager{dst: f, argv: []string{"/nonexistent/pager"}, maxRows: 1}
	_, _ = p.Write([]byte("one\n"))
	_, _ = p.Write([]byte("two\n"))
	p.stop()
	got, err := os.ReadFile(f.Name())
	if err != nil || string(got) != "one\ntwo\n" {
		t.Fatalf("%q %v", got, err)
	}
}
