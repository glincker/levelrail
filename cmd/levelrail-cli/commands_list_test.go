package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCommandsJSON(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run("lr", []string{"commands", "--json"}, &out, &errb, envMap()); code != exitOK {
		t.Fatalf("exit = %d, stderr = %q", code, errb.String())
	}
	var list []commandEntry
	if err := json.Unmarshal(out.Bytes(), &list); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	byName := map[string]commandEntry{}
	for _, e := range list {
		byName[e.Command] = e
	}
	for _, want := range []string{"apps", "apps create", "up"} {
		if e, ok := byName[want]; !ok || e.Usage == "" {
			t.Errorf("command %q = %+v, present %v", want, e, ok)
		}
	}
}

func TestCommandFromHelp(t *testing.T) {
	got := commandFromHelp("lr", "apps list", "Usage:\n  levelrail-cli apps list [flags]     list apps\n", "")
	if got.Usage != "lr apps list [flags]" || got.Summary != "list apps" {
		t.Errorf("entry = %+v", got)
	}
}
