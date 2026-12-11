package clistyle

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var update = flag.Bool("update", false, "rewrite golden files")

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

var sizes = map[string]LogoSize{"compact": LogoCompact, "medium": LogoMedium, "wordmark": LogoWordmark}
var modes = []Mode{ModeNone, Mode16, Mode256, ModeTrueColor}

func TestLogo_Golden(t *testing.T) {
	for name, size := range sizes {
		for _, m := range modes {
			t.Run(name+"_"+m.String(), func(t *testing.T) {
				got := LogoString(size, m, false, true)
				path := filepath.Join("testdata", "logo_"+name+"_"+m.String()+".golden")
				if *update {
					if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(path) //nolint:gosec // fixed testdata path
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Fatalf("golden mismatch for %s", path)
				}
			})
		}
	}
}

func TestLogo_Fits80Columns(t *testing.T) {
	for name, size := range sizes {
		for _, m := range modes {
			for _, uni := range []bool{true, false} {
				out := ansiRe.ReplaceAllString(LogoString(size, m, true, uni), "")
				for _, line := range strings.Split(out, "\n") {
					if w := utf8.RuneCountInString(line); w > 80 {
						t.Fatalf("%s %s: line is %d columns", name, m, w)
					}
				}
			}
		}
	}
}

func TestLogo_NoEscapesWhenOff(t *testing.T) {
	for _, size := range sizes {
		for _, light := range []bool{false, true} {
			if strings.Contains(LogoString(size, ModeNone, light, true), "\x1b") {
				t.Fatal("escape code in none mode")
			}
		}
	}
	if strings.Contains(LogoString(LogoMedium, ModeTrueColor, false, false), "\x1b") {
		t.Fatal("ascii fallback must not color")
	}
}

func TestLogo_ASCIIFallback(t *testing.T) {
	got := LogoString(LogoMedium, ModeNone, false, false)
	for _, r := range got {
		if r > 127 {
			t.Fatalf("non ascii rune %q", r)
		}
	}
}

func TestRenderLogo_Writes(t *testing.T) {
	var b strings.Builder
	if err := RenderLogo(&b, LogoCompact, ModeNone, false, true); err != nil {
		t.Fatal(err)
	}
	if b.String() != LogoString(LogoCompact, ModeNone, false, true) {
		t.Fatal("mismatch")
	}
}

func TestShowLogo(t *testing.T) {
	base := LogoState{IsTTY: true, CurrentVersion: "1.6.0"}
	with := func(f func(*LogoState)) LogoState { s := base; f(&s); return s }
	tests := []struct {
		name string
		s    LogoState
		size LogoSize
		show bool
	}{
		{"first run", with(func(s *LogoState) { s.Context = CtxFirstRun }), LogoMedium, true},
		{"first run done", with(func(s *LogoState) { s.Context = CtxFirstRun; s.FirstRunDone = true }), LogoMedium, false},
		{"version", with(func(s *LogoState) { s.Context = CtxVersion }), LogoCompact, true},
		{"help", with(func(s *LogoState) { s.Context = CtxHelp }), LogoCompact, true},
		{"version flag", with(func(s *LogoState) { s.Context = CtxVersionFlg }), LogoCompact, false},
		{"other command", with(func(s *LogoState) { s.Context = CtxOther }), LogoCompact, false},
		{"update first time", with(func(s *LogoState) { s.Context = CtxUpdateDone; s.LastLogoShown = "1.5.0" }), LogoCompact, true},
		{"update already shown", with(func(s *LogoState) { s.Context = CtxUpdateDone; s.LastLogoShown = "1.6.0" }), LogoCompact, false},
		{"json", with(func(s *LogoState) { s.Context = CtxVersion; s.JSON = true }), LogoCompact, false},
		{"ci", with(func(s *LogoState) { s.Context = CtxFirstRun; s.CI = true }), LogoMedium, false},
		{"not a tty", with(func(s *LogoState) { s.Context = CtxVersion; s.IsTTY = false }), LogoCompact, false},
		{"no banner", with(func(s *LogoState) { s.Context = CtxVersion; s.NoBanner = true }), LogoCompact, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			size, show := ShowLogo(tt.s)
			if show != tt.show || (show && size != tt.size) {
				t.Fatalf("got %v %v", size, show)
			}
		})
	}
}
