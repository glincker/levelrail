package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/cliupdate"
)

// cliCopy is one installed command line tool, with links resolved.
type cliCopy struct {
	Path, Resolved, Method string
}

// cliCopies lists the distinct copies on PATH under either name, in the order the shell finds them.
func cliCopies(pathList string) []cliCopy {
	// ref: ac6b4726240c
	var out []cliCopy
	seen := map[string]bool{}
	for _, name := range append(cliNames(), cliupdate.AliasName) {
		for _, dir := range filepath.SplitList(pathList) {
			if !filepath.IsAbs(dir) {
				continue
			}
			p := filepath.Join(dir, name)
			info, err := os.Stat(p)
			if err != nil || info.IsDir() || info.Mode()&fs.FileMode(0o111) == 0 {
				continue
			}
			resolved, err := filepath.EvalSymlinks(p)
			if err != nil || seen[resolved] {
				continue
			}
			seen[resolved] = true
			out = append(out, cliCopy{Path: p, Resolved: resolved, Method: cliupdate.DetectMethod(resolved, nil)})
		}
	}
	return out
}

// cliNames is the long binary name and the short command; either may be what is installed.
func cliNames() []string {
	names := []string{brand.DefaultClientCommand()}
	if b, err := brand.LoadEmbedded(); err == nil && b.CLIBinaryName != names[0] {
		names = append([]string{b.CLIBinaryName}, names...)
	}
	return names
}

// removeCommand is how to get rid of one copy. Nothing here runs it.
func removeCommand(c cliCopy) string {
	switch c.Method {
	case cliupdate.MethodBrew:
		return "brew uninstall " + strings.TrimSuffix(cliNames()[0], "-cli")
	case cliupdate.MethodNPM:
		return "npm uninstall --global " + cliNames()[0]
	case cliupdate.MethodPNPM:
		return "pnpm remove --global " + cliNames()[0]
	case cliupdate.MethodYarn:
		return "yarn global remove " + cliNames()[0]
	case cliupdate.MethodApp:
		return "it is part of the app at " + c.Resolved
	}
	return "rm " + shellQuote(c.Path)
}

func describeCopies(copies []cliCopy) (message, fix string) {
	lines := make([]string, 0, len(copies))
	removals := make([]string, 0, len(copies))
	for i, c := range copies {
		lines = append(lines, fmt.Sprintf("%s (%s)", c.Path, c.Method))
		if i > 0 {
			removals = append(removals, removeCommand(c))
		}
	}
	return fmt.Sprintf("%d copies are installed, %s runs: %s", len(copies), copies[0].Path, strings.Join(lines, ", ")),
		"keep one; to remove the others: " + strings.Join(removals, "; ")
}

func localCopiesCheck(lookupEnv func(string) (string, bool)) (doctorCheckResource, bool) {
	path, _ := lookupEnv("PATH")
	copies := cliCopies(path)
	if runtime.GOOS == "windows" || len(copies) < 2 {
		return doctorCheckResource{}, false
	}
	message, fix := describeCopies(copies)
	return doctorCheckResource{Code: "cli_copies", Name: "Command line copies", Group: localDoctorGroupHost,
		Status: "warn", Message: message, Fix: fix}, true
}

// noteOtherCopies says after an update why an old version may still answer.
func noteOtherCopies(w io.Writer, lookupEnv func(string) (string, bool)) {
	if c, ok := localCopiesCheck(lookupEnv); ok {
		_, _ = fmt.Fprintf(w, "note: %s. %s\n", c.Message, c.Fix)
	}
}
