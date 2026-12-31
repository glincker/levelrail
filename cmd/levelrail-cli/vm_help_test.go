package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clitree"
)

func TestVMHelpShortAndPerCommand(t *testing.T) {
	var short bytes.Buffer
	if !printVMHelp("lr", nil, &short) {
		t.Fatal("no help")
	}
	for verb := range clitree.Tree["vm"].Subs {
		if !strings.Contains(short.String(), "lr vm "+verb) {
			t.Errorf("short help misses %s", verb)
		}
	}
	for _, args := range [][]string{{"start", "--help"}, {"help", "start"}} {
		var out bytes.Buffer
		if !printVMHelp("lr", args, &out) || !strings.Contains(out.String(), "lr vm start") ||
			!strings.Contains(out.String(), "allow-low-disk") || strings.Contains(out.String(), "lr vm stop") {
			t.Errorf("%v: %s", args, out.String())
		}
	}
	var all bytes.Buffer
	if !printVMHelp("lr", []string{"help", "all"}, &all) || !strings.Contains(all.String(), "APP_VM_BOOT_TIMEOUT") {
		t.Error("help all lost the long text")
	}
	if printVMHelp("lr", []string{"start"}, &all) {
		t.Error("a command was taken as help")
	}
}
