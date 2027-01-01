package main

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestRun_MigrateCpanelRefusesBadInput(t *testing.T) {
	for _, args := range [][]string{{}, {filepath.Join(t.TempDir(), "none.tar.gz"), "--json"}, {"a", "b"}} {
		var out, errOut bytes.Buffer
		if code := runMigrateCpanel("cli", args, &out, &errOut); code != exitValidation {
			t.Errorf("%v: code %d %s%s", args, code, out.String(), errOut.String())
		}
	}
}
