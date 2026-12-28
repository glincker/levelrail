package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestUsageErrorsPrintJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"apps", "get", "--json"},
		{"apps", "list", "--zz-probe", "--json"},
		{"bogus", "--json"},
	} {
		var out, errb bytes.Buffer
		code := run("lr", args, &out, &errb, envMap())
		var got jsonError
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("%v: stdout is not one JSON object: %v, %q", args, err, out.String())
		}
		if code != exitUsage || got.ExitCode != exitUsage || got.Error == "" || len(got.Next) != 1 || errb.Len() == 0 {
			t.Errorf("%v: code=%d error=%+v stderr=%q", args, code, got, errb.String())
		}
	}
}
