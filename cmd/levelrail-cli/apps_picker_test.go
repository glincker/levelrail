package main

import (
	"bytes"
	"flag"
	"strings"
	"testing"
)

func TestRequireOneArgPicksApp(t *testing.T) {
	t.Chdir(t.TempDir())
	oldNames, oldIn, oldCI := pickerAppNames, pickerInput, ciMode
	defer func() { pickerAppNames, pickerInput, ciMode = oldNames, oldIn, oldCI }()
	pickerAppNames = func(string, *flag.FlagSet) []string { return []string{"api", "web", "worker"} }

	ciMode = false
	pickerInput = strings.NewReader("wor\n")
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	var errBuf bytes.Buffer
	if got, ok := requireOneArg(fs, &errBuf, "levelrail-cli", "apps logs", "app name"); !ok || got != "worker" {
		t.Fatalf("picker got (%q, %v)", got, ok)
	}

	ciMode = true
	errBuf.Reset()
	if _, ok := requireOneArg(fs, &errBuf, "levelrail-cli", "apps logs", "app name"); ok {
		t.Fatal("CI mode must not pick")
	}
	if !strings.Contains(errBuf.String(), "valid apps: api, web, worker") {
		t.Fatalf("CI error lacks names: %q", errBuf.String())
	}
}

func TestMissingDatabaseNamePick(t *testing.T) {
	oldNames, oldIn, oldCI, oldJSON := pickerDatabaseNames, pickerInput, ciMode, errorsAsJSON
	defer func() { pickerDatabaseNames, pickerInput, ciMode, errorsAsJSON = oldNames, oldIn, oldCI, oldJSON }()
	pickerDatabaseNames = func(string, *flag.FlagSet) []string { return []string{"cache", "main"} }
	errorsAsJSON = false

	cases := []struct {
		name, cmd, input string
		ci, json         bool
		want             string
	}{
		{name: "picks on a terminal", cmd: "databases get", input: "2\n", want: "main"},
		{name: "no pick in CI", cmd: "databases get", input: "2\n", ci: true},
		{name: "no pick with --json", cmd: "databases get", input: "2\n", json: true},
		{name: "destructive pick is not consent", cmd: "databases delete", input: "2\n\n"},
		{name: "destructive pick then yes", cmd: "databases delete", input: "2\ny\n", want: "main"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ciMode, pickerInput = tc.ci, strings.NewReader(tc.input)
			fs := flag.NewFlagSet("t", flag.ContinueOnError)
			fs.Bool("json", tc.json, "")
			var errBuf bytes.Buffer
			got, ok := requireOneArg(fs, &errBuf, "levelrail-cli", tc.cmd, "database name")
			if got != tc.want || ok != (tc.want != "") {
				t.Fatalf("got (%q, %v), want %q, stderr %q", got, ok, tc.want, errBuf.String())
			}
		})
	}
}
