package diagnose

import (
	"regexp"
	"strings"
)

// Cause codes of native code that cannot run on the image or the CPU.
const (
	CauseLibcMismatch   = "LIBC_MISMATCH"
	CauseIllegalCPUCode = "ILLEGAL_CPU_INSTRUCTION"
	CauseNativeCrash    = "NATIVE_CRASH"
)

const (
	exitSIGILL  = 132
	exitSIGSEGV = 139
)

var (
	glibcMissingRe = regexp.MustCompile("version [`']GLIBC(?:XX)?_([0-9.]+)' not found")
	muslLoaderRe   = regexp.MustCompile(`Error loading shared library ld-linux[^\s:]*|Error relocating [^\s:]+\.(?:node|so)[^\s:]*: .*symbol not found`)
	illegalCodeRe  = regexp.MustCompile(`\bSIGILL\b|Illegal instruction(?: \(core dumped\))?\s*$`)
	// Go's "segmentation violation" is a nil pointer in the app, not a native module.
	segfaultRe = regexp.MustCompile(`Segmentation fault|signal SIGSEGV\b|Fatal Python error: Segmentation`)
	alpineRe   = regexp.MustCompile(`(?i)\balpine\b|\bmusl\b|\bapk add\b`)
)

func ruleLibcMismatch(_ Input, lines []line) *Cause {
	// ref: 012ea7ae5933
	if l, _, ok := firstMatch(lines, muslLoaderRe); ok {
		return libcCause(l,
			"A compiled module was built for glibc, but this image uses Alpine, which ships musl instead.",
			"Use a Debian based image (for example node:22-slim instead of node:22-alpine), or rebuild the module inside the Alpine image so it links against musl.")
	}
	l, m, ok := firstMatch(lines, glibcMissingRe)
	if !ok {
		return nil
	}
	if _, alpine := firstMatchAnyText(lines, alpineRe); alpine {
		return libcCause(l,
			"A compiled module needs glibc "+m[1]+", but this image uses Alpine, which ships musl instead.",
			"Use a Debian based image (for example node:22-slim instead of node:22-alpine), or rebuild the module inside the Alpine image so it links against musl.")
	}
	return libcCause(l,
		"A compiled module needs glibc "+m[1]+", which is newer than the one in this Debian or Ubuntu based image.",
		"Move the runtime image to a newer release (for example bookworm to trixie), or compile the module on the same base image the app runs on, then redeploy.")
}

func firstMatchAnyText(lines []line, re *regexp.Regexp) (line, bool) {
	l, _, ok := firstMatch(lines, re)
	return l, ok
}

func libcCause(l line, explanation, hint string) *Cause {
	return &Cause{
		Code:        CauseLibcMismatch,
		Title:       "Compiled module does not match the base image",
		Explanation: explanation,
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
		Fixes:       []Fix{{Label: "Match the base image to the compiled module", Kind: FixManual, Hint: hint, Redeploy: true}},
	}
}

func ruleIllegalInstruction(in Input, lines []line) *Cause {
	ev, ok := signalEvidence(in, lines, illegalCodeRe, exitSIGILL, "SIGILL")
	if !ok {
		return nil
	}
	return &Cause{
		Code:        CauseIllegalCPUCode,
		Title:       "Program uses instructions this CPU does not have",
		Explanation: "A compiled program was stopped by SIGILL. It was usually built for a newer CPU than the one on this node.",
		Confidence:  ConfidenceMedium,
		Evidence:    []Signal{ev},
		Fixes:       []Fix{{Label: "Build for this node's CPU", Kind: FixManual, Hint: "Rebuild without CPU specific flags such as -march=native, pick a baseline build of the library, or move the app to a node with a newer CPU.", Redeploy: true}},
	}
}

func ruleSegfault(in Input, lines []line) *Cause {
	ev, ok := signalEvidence(in, lines, segfaultRe, exitSIGSEGV, "SIGSEGV")
	if !ok || strings.Contains(ev.Excerpt, "segmentation violation") {
		return nil
	}
	hint := "Reinstall native modules inside the image the app runs on instead of copying them from another machine, and check that the runtime version matches the one they were built for."
	if _, alpine := firstMatchAnyText(lines, alpineRe); alpine {
		hint = "This image uses Alpine (musl), which some native modules do not support. Use a Debian based image such as the -slim variant."
	}
	return &Cause{
		Code:        CauseNativeCrash,
		Title:       "Native code crashed (segmentation fault)",
		Explanation: "A compiled module or program crashed with a segmentation fault. This is usually a native module built for a different base image or runtime version.",
		Confidence:  ConfidenceMedium,
		Evidence:    []Signal{ev},
		Fixes:       []Fix{{Label: "Rebuild native modules for this image", Kind: FixManual, Hint: hint, Redeploy: true}},
	}
}

func signalEvidence(in Input, lines []line, re *regexp.Regexp, exit int, name string) (Signal, bool) {
	if l, _, ok := firstMatch(lines, re); ok {
		return evidence(l), true
	}
	if f := in.Facts; f.HasExit && f.ExitCode == exit && !f.ForcedStop && !f.BuildFailed {
		return Signal{Source: "container_state", Excerpt: "exit code " + itoa(exit) + " (" + name + ")"}, true
	}
	return Signal{}, false
}
