package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/glincker/levelrail/internal/macosrt"
	"github.com/glincker/levelrail/internal/vmruntime"
)

func printSystemExtensions(w io.Writer, found []macosrt.SystemExtension, vmDir string) {
	// ref: 8f263530a4c4
	if len(found) == 0 {
		_, _ = fmt.Fprintln(w, "No security tools or network filters are loaded as system extensions.")
		return
	}
	for _, x := range found {
		state := "active"
		if x.Waiting {
			state = "waiting for approval"
		}
		_, _ = fmt.Fprintf(w, "%s (%s, %s, %s)\n", x.Name, x.Kind, x.BundleID, state)
	}
	_, _ = fmt.Fprintf(w, `
Tools like these can slow the VM disk or block its traffic. This does not show that one of them is the cause.
If IT wants to exclude the VM folder from scanning, it is:
  %s
An exclusion means malware inside that folder is not found.
`, vmDir)
}

// runDoctorSecurityTools is "doctor --security-tools". It reads only and records nothing.
func runDoctorSecurityTools(prog string, stdout, stderr io.Writer) int {
	if runtime.GOOS != "darwin" {
		_, _ = fmt.Fprintf(stderr, "%s doctor --security-tools: macOS only\n", prog)
		return exitUsage
	}
	out, err := exec.CommandContext(context.Background(), "systemextensionsctl", "list").Output()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s doctor: could not list system extensions: %v\n", prog, err)
		return vmExitFail
	}
	settings, err := vmruntime.DefaultPath()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s doctor: %v\n", prog, err)
		return vmExitFail
	}
	printSystemExtensions(stdout, macosrt.ParseSystemExtensions(string(out)), filepath.Dir(settings))
	return exitOK
}
