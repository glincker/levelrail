// Package clistyle is the single place for terminal color, semantic styles and
// the ASCII logo. It only writes to the io.Writer it is given.
package clistyle

import (
	"io"
	"os"
	"runtime"
	"strings"

	"golang.org/x/term"
)

// Mode is the color depth a stream can show.
type Mode int

// Color depths from none to 24 bit.
const (
	ModeNone Mode = iota
	Mode16
	Mode256
	ModeTrueColor
)

func (m Mode) String() string {
	switch m {
	case Mode16:
		return "16"
	case Mode256:
		return "256"
	case ModeTrueColor:
		return "truecolor"
	}
	return "none"
}

// Lookup reads one environment variable, like os.LookupEnv.
type Lookup func(string) (string, bool)

// Options are the caller side switches (flags and resolved CI mode).
type Options struct {
	NoColor bool // --no-color
	JSON    bool // --json always means no color
	CI      bool // resolved CI mode
	// GOOS is runtime.GOOS when empty. Tests set it.
	GOOS string
}

// DetectMode decides the color depth for w. Only a *os.File can be a terminal.
func DetectMode(lookup Lookup, w io.Writer, opts Options) Mode {
	return DetectModeTTY(lookup, isTerminal(w), opts)
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// DetectModeTTY is the pure core of DetectMode.
func DetectModeTTY(lookup Lookup, isTTY bool, opts Options) Mode {
	if opts.NoColor || opts.JSON {
		return ModeNone
	}
	if v, ok := lookup("NO_COLOR"); ok && v != "" {
		return ModeNone
	}
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	forced, level := forceLevel(lookup)
	if !forced {
		if v, ok := lookup("CLICOLOR"); ok && v == "0" {
			return ModeNone
		}
		if t, _ := lookup("TERM"); t == "dumb" {
			return ModeNone
		}
		if opts.CI || !isTTY {
			return ModeNone
		}
		// Legacy Windows consoles do not understand ANSI sequences.
		if goos == "windows" && !windowsANSI(lookup) {
			return ModeNone
		}
	}
	if level > 0 {
		return level
	}
	return depth(lookup)
}

// forceLevel reports a forced color request and an explicit depth (FORCE_COLOR 1, 2, 3).
func forceLevel(lookup Lookup) (bool, Mode) {
	if v, ok := lookup("FORCE_COLOR"); ok && v != "" && v != "0" && v != "false" {
		switch v {
		case "1":
			return true, Mode16
		case "2":
			return true, Mode256
		case "3":
			return true, ModeTrueColor
		}
		return true, 0
	}
	if v, ok := lookup("CLICOLOR_FORCE"); ok && v != "" && v != "0" {
		return true, 0
	}
	return false, 0
}

func depth(lookup Lookup) Mode {
	if v, _ := lookup("COLORTERM"); v == "truecolor" || v == "24bit" {
		return ModeTrueColor
	}
	if t, _ := lookup("TERM"); strings.Contains(t, "256color") {
		return Mode256
	}
	return Mode16
}

func windowsANSI(lookup Lookup) bool {
	for _, k := range []string{"WT_SESSION", "ANSICON", "TERM_PROGRAM"} {
		if v, ok := lookup(k); ok && v != "" {
			return true
		}
	}
	if v, _ := lookup("ConEmuANSI"); v == "ON" {
		return true
	}
	t, _ := lookup("TERM")
	return t != ""
}

// UnicodeOK is false for consoles that cannot draw the block characters.
func UnicodeOK(lookup Lookup) bool {
	if t, _ := lookup("TERM"); t == "linux" {
		return false
	}
	if v, _ := lookup("LC_ALL"); v == "C" || v == "POSIX" {
		return false
	}
	return true
}
