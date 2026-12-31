package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

// vmDocExempt are commands a person does not type, so the hand written page leaves them out.
var vmDocExempt = map[string]string{
	"watch": "started by vm start, not by a person",
	"token": "used by the desktop app to sign in",
}

func TestEveryVMCommandCanBeFound(t *testing.T) {
	page, err := os.ReadFile("../../docs/desktop-runtime.md")
	if err != nil {
		t.Fatal(err)
	}
	help := fmt.Sprintf(vmUsage, "lr")
	for verb := range clitree.Tree["vm"].Subs {
		if !strings.Contains(help, "lr vm "+verb) {
			t.Errorf("vm %s is missing from vm help all", verb)
		}
		if vmDocExempt[verb] == "" && !strings.Contains(string(page), "vm "+verb) {
			t.Errorf("vm %s is missing from docs/desktop-runtime.md", verb)
		}
	}
}

func TestVMCommandsHaveAReferenceLine(t *testing.T) {
	page, err := os.ReadFile("../../docs/cli-reference.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(page), "\n## Private macOS VM\n")
	if !ok {
		t.Fatal("docs/cli-reference.md has no Private macOS VM section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	listed := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^levelrail-cli vm ([a-z-]+)`).FindAllStringSubmatch(section, -1) {
		listed[m[1]] = true
	}
	for verb := range clitree.Tree["vm"].Subs {
		if vmDocExempt[verb] == "" && !listed[verb] {
			t.Errorf("vm %s has no usage line in docs/cli-reference.md", verb)
		}
	}
	help := fmt.Sprintf(vmUsage, "lr")
	for verb := range listed {
		if _, ok := clitree.Tree["vm"].Subs[verb]; !ok && !strings.Contains(help, "lr vm "+verb) {
			t.Errorf("docs/cli-reference.md names vm %s, which does not exist", verb)
		}
	}
}
