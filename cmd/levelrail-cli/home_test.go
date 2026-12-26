package main

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// setTestHome points the home directory at dir on every OS: Windows reads USERPROFILE.
func setTestHome(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func TestHomeMenuPick(t *testing.T) {
	oldRun, oldConfirm, oldIn := homeRun, homeConfirm, stdinSource
	t.Cleanup(func() { homeRun, homeConfirm, stdinSource = oldRun, oldConfirm, oldIn })

	const prog = "levelrail-cli"
	commands := []string{prog + " doctor", prog + " up", prog + " apps diagnose 'a b'", "rm -rf /"}
	cases := []struct {
		name    string
		input   string
		deny    bool
		want    []string
		confirm bool
	}{
		{name: "empty enter exits", input: "\n"},
		{name: "out of range", input: "9\n"},
		{name: "read only runs", input: "1\n", want: []string{"doctor"}},
		{name: "change confirms", input: "2\n", want: []string{"up"}, confirm: true},
		{name: "declined", input: "2\n", deny: true, confirm: true},
		{name: "quoted name refused", input: "3\n"},
		{name: "other program refused", input: "4\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ran []string
			asked := false
			stdinSource = strings.NewReader(tc.input)
			homeRun = func(_ string, args []string, _, _ io.Writer, _ func(string) (string, bool)) int {
				ran = args
				return exitOK
			}
			homeConfirm = func(string, io.Writer) error {
				asked = true
				if tc.deny {
					return errors.New("cancelled")
				}
				return nil
			}
			pickHomeNext(prog, commands, io.Discard, io.Discard, func(string) (string, bool) { return "", false })
			if !slices.Equal(ran, tc.want) || asked != tc.confirm {
				t.Errorf("ran %v (confirm %v), want %v (confirm %v)", ran, asked, tc.want, tc.confirm)
			}
		})
	}
}
