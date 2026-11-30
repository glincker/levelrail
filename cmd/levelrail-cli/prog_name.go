package main

import (
	"runtime"
	"strings"
)

const (
	canonicalProg = "levelrail-cli"
	shortProg     = "lrail"
)

// normalizeProg picks the display name from argv[0]. Only the two known names
// are honoured so a renamed copy or a test binary keeps the canonical output.
func normalizeProg(arg0 string) string {
	return normalizeProgFor(arg0, runtime.GOOS == "windows")
}

func normalizeProgFor(arg0 string, windows bool) string {
	base := arg0
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	if windows {
		base = strings.ToLower(base)
		base = strings.TrimSuffix(base, ".exe")
	}
	if base == shortProg {
		return shortProg
	}
	return canonicalProg
}
