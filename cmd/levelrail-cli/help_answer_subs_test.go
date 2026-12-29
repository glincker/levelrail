package main

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func TestGeneratedHelpListsOneSubcommandPerLine(t *testing.T) {
	got := generatedHelp("lr", []string{"apps"}, map[string]*clitree.Node{"create": nil, "zz-none": nil})
	for _, want := range []string{"\nSubcommands:\n", "\n  create ", "create an app\n", "\n  zz-none\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("help lacks %q:\n%s", want, got)
		}
	}
}
