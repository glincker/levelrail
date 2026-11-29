package clistyle

import "testing"

func env(kv ...string) Lookup {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestColorMode_Matrix(t *testing.T) {
	tests := []struct {
		name string
		env  Lookup
		tty  bool
		opts Options
		want Mode
	}{
		{"tty plain", env(), true, Options{}, Mode16},
		{"tty 256", env("TERM", "xterm-256color"), true, Options{}, Mode256},
		{"tty truecolor", env("COLORTERM", "truecolor"), true, Options{}, ModeTrueColor},
		{"tty 24bit", env("COLORTERM", "24bit", "TERM", "xterm-256color"), true, Options{}, ModeTrueColor},
		{"not a tty", env("COLORTERM", "truecolor"), false, Options{}, ModeNone},
		{"NO_COLOR", env("NO_COLOR", "1"), true, Options{}, ModeNone},
		{"NO_COLOR empty ignored", env("NO_COLOR", ""), true, Options{}, Mode16},
		{"NO_COLOR beats FORCE_COLOR", env("NO_COLOR", "1", "FORCE_COLOR", "1"), true, Options{}, ModeNone},
		{"NO_COLOR beats CLICOLOR_FORCE", env("NO_COLOR", "1", "CLICOLOR_FORCE", "1"), false, Options{}, ModeNone},
		{"CLICOLOR 0", env("CLICOLOR", "0"), true, Options{}, ModeNone},
		{"CLICOLOR 1", env("CLICOLOR", "1"), true, Options{}, Mode16},
		{"TERM dumb", env("TERM", "dumb"), true, Options{}, ModeNone},
		{"FORCE_COLOR non tty", env("FORCE_COLOR", "1"), false, Options{}, Mode16},
		{"FORCE_COLOR 2", env("FORCE_COLOR", "2"), false, Options{}, Mode256},
		{"FORCE_COLOR 3", env("FORCE_COLOR", "3"), false, Options{}, ModeTrueColor},
		{"FORCE_COLOR true uses COLORTERM", env("FORCE_COLOR", "true", "COLORTERM", "truecolor"), false, Options{}, ModeTrueColor},
		{"FORCE_COLOR 0", env("FORCE_COLOR", "0"), false, Options{}, ModeNone},
		{"CLICOLOR_FORCE", env("CLICOLOR_FORCE", "1", "TERM", "xterm-256color"), false, Options{}, Mode256},
		{"CLICOLOR_FORCE 0", env("CLICOLOR_FORCE", "0"), false, Options{}, ModeNone},
		{"force beats dumb", env("FORCE_COLOR", "1", "TERM", "dumb"), false, Options{}, Mode16},
		{"force beats CLICOLOR 0", env("FORCE_COLOR", "1", "CLICOLOR", "0"), true, Options{}, Mode16},
		{"CI off", env(), true, Options{CI: true}, ModeNone},
		{"CI forced on", env("FORCE_COLOR", "1"), true, Options{CI: true}, Mode16},
		{"--no-color", env("COLORTERM", "truecolor"), true, Options{NoColor: true}, ModeNone},
		{"--no-color beats force", env("FORCE_COLOR", "3"), true, Options{NoColor: true}, ModeNone},
		{"--json beats force", env("FORCE_COLOR", "3"), true, Options{JSON: true}, ModeNone},
		{"windows legacy", env(), true, Options{GOOS: "windows"}, ModeNone},
		{"windows terminal", env("WT_SESSION", "x"), true, Options{GOOS: "windows"}, Mode16},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DetectModeTTY(tt.env, tt.tty, tt.opts); got != tt.want {
				t.Fatalf("got %s want %s", got, tt.want)
			}
		})
	}
}

func TestUnicodeOK(t *testing.T) {
	if UnicodeOK(env("TERM", "linux")) || UnicodeOK(env("LC_ALL", "C")) {
		t.Fatal("expected no unicode")
	}
	if !UnicodeOK(env("TERM", "xterm")) {
		t.Fatal("expected unicode")
	}
}

func TestStyler_NoneIsPlain(t *testing.T) {
	s := New(ModeNone, false)
	for _, got := range []string{s.OK("a"), s.Warn("a"), s.Fail("a"), s.Hint("a"), s.Muted("a"), s.Brand("a"), s.Accent("a")} {
		if got != "a" {
			t.Fatalf("got %q", got)
		}
	}
}

func TestStyler_Colors(t *testing.T) {
	if got := New(ModeTrueColor, false).Warn("w"); got != "\x1b[38;2;251;191;36mw\x1b[0m" {
		t.Fatalf("got %q", got)
	}
	if got := New(Mode256, true).Brand("b"); got != "\x1b[38;5;31mb\x1b[0m" {
		t.Fatalf("got %q", got)
	}
	if got := New(Mode16, false).Fail("f"); got != "\x1b[31mf\x1b[0m" {
		t.Fatalf("got %q", got)
	}
}
