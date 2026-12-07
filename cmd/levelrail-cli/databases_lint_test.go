package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestDatabasesLint(t *testing.T) {
	tests := []struct {
		name string
		args []string
		sql  string
		code int
		want string
	}{
		{"warn only by default", []string{"-"}, "drop table a;", exitOK, "drop_table"},
		{"fail on critical", []string{"--fail-on", "critical", "-"}, "drop table a;", exitCheckFailed, "drop_table"},
		{"warn below critical", []string{"--fail-on", "critical", "-"}, "create index i on a (b);", exitOK, "index_not_concurrent"},
		{"fail on warn", []string{"--fail-on", "warn", "-"}, "create index i on a (b);", exitCheckFailed, "index_not_concurrent"},
		{"clean", []string{"--fail-on", "warn", "-"}, "select 1;", exitOK, "0 finding(s)"},
		{"bad dialect", []string{"--dialect", "x", "-"}, "", exitUsage, ""},
		{"no files", nil, "", exitUsage, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := lintSQLFiles("cli", tt.args, strings.NewReader(tt.sql), &out, &errOut)
			if code != tt.code || !strings.Contains(out.String(), tt.want) {
				t.Fatalf("code %d out %q err %q", code, out.String(), errOut.String())
			}
		})
	}
}
