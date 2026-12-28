package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/clistyle"
)

func TestMarkText(t *testing.T) {
	plain := clistyle.New(clistyle.ModeNone, false)
	if got := markText(plain, true, markOK, "Healthy"); got != "Healthy" {
		t.Errorf("unstyled = %q", got)
	}
	color := clistyle.New(clistyle.Mode16, false)
	if got := markText(color, false, markFail, "Attention needed"); got != "x Attention needed" {
		t.Errorf("ascii = %q", got)
	}
}

func TestInvokedName(t *testing.T) {
	old := cliProg
	t.Cleanup(func() { cliProg = old })
	in := "Run \"levelrail-cli auth login --reauth\", saved in ~/.config/levelrail-cli/credentials"
	cliProg = shortProg
	if got, want := invokedName(in), "Run \"lrail auth login --reauth\", saved in ~/.config/levelrail-cli/credentials"; got != want {
		t.Errorf("invokedName = %q", got)
	}
	cliProg = canonicalProg
	if got := invokedName(in); got != in {
		t.Errorf("canonical changed: %q", got)
	}
}
