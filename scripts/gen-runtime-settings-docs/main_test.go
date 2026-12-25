package main

import "testing"

func TestEscKeepsMDXSyntaxOutsideCode(t *testing.T) {
	got := esc("a <b> {c} `<d> {e}`")
	want := "a &lt;b> &#123;c&#125; `<d> {e}`"
	if got != want {
		t.Errorf("esc() = %q, want %q", got, want)
	}
}
