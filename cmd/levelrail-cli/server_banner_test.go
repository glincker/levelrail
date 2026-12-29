package main

import (
	"bytes"
	"testing"

	"github.com/glincker/levelrail/internal/clistyle"
)

func TestWriteServerBanner(t *testing.T) {
	var out bytes.Buffer
	writeServerBanner(&out, clistyle.Styler{}, "https://a.example", "default")
	if out.Len() != 0 {
		t.Fatalf("unstyled output = %q, want nothing", out.String())
	}

	style := clistyle.New(clistyle.Mode16, false)
	writeServerBanner(&out, style, "https://user:secret@a.example/base?token=x", "work")
	if want := style.Muted("server: https://a.example/base  profile: work") + "\n"; out.String() != want {
		t.Fatalf("banner = %q, want %q", out.String(), want)
	}
}
