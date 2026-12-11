package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestLogo_VersionAndHelp(t *testing.T) {
	oldTTY, oldCI := writerIsTTY, forceCI
	t.Cleanup(func() { writerIsTTY, forceCI = oldTTY, oldCI })
	forceCI = false
	tests := []struct {
		args []string
		tty  bool
		env  map[string]string
		want bool
	}{
		{args: []string{"version"}, tty: true, want: true},
		{args: []string{"help"}, tty: true, want: true},
		{args: []string{}, tty: true, want: true},
		{args: []string{"--version"}, tty: true},
		{args: []string{"version", "--json"}, tty: true},
		{args: []string{"version"}},
		{args: []string{"help"}},
		{args: []string{"version"}, tty: true, env: map[string]string{"CI": "true"}},
		{args: []string{"help"}, tty: true, env: map[string]string{"LEVELRAIL_NO_BANNER": "1"}},
	}
	for _, tt := range tests {
		writerIsTTY = func(io.Writer) bool { return tt.tty }
		var out, errb bytes.Buffer
		env := func(k string) (string, bool) { v, ok := tt.env[k]; return v, ok }
		run("levelrail-cli", tt.args, &out, &errb, env)
		if got := strings.Contains(out.String()+errb.String(), "▟██▙"); got != tt.want {
			t.Errorf("%v tty=%v env=%v: logo=%v, want %v", tt.args, tt.tty, tt.env, got, tt.want)
		}
	}
}
