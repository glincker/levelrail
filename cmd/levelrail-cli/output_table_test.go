package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/clistyle"
)

func TestStatusTableRender(t *testing.T) {
	tbl := statusTable{header: []string{"NAME", "STATE", "NODE"}, col: 1}
	tbl.add(markFail, "failed", "failed", "(local)")

	var plain bytes.Buffer
	tbl.render(&plain, clistyle.Styler{}, true)
	if want := "NAME    STATE   NODE\nfailed  failed  (local)\n"; plain.String() != want {
		t.Fatalf("plain = %q, want %q", plain.String(), want)
	}

	style := clistyle.New(clistyle.Mode16, false)
	var painted bytes.Buffer
	tbl.render(&painted, style, false)
	got := painted.String()
	if !strings.Contains(got, style.Fail("x failed")) || !strings.Contains(got, "\nfailed  ") {
		t.Fatalf("only the state cell should be painted: %q", got)
	}
}
