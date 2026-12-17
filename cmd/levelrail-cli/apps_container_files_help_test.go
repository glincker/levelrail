package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestContainerFilesHelpListsWriteVerbs(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"apps", "container-files", "--help"}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit = %d, stderr = %s", got, stderr.String())
	}
	for _, want := range []string{"put <name> <path> --from", "mkdir <name> <path>", "rm <name> <path> [--recursive]", "--param path="} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("help misses %q: %s", want, stderr.String())
		}
	}
}
