package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/macosrt"
	"github.com/glincker/levelrail/internal/vmruntime"
)

func autostartLabel() string {
	// ref: f34254dbad1f
	name := "levelrail"
	if b, err := brand.LoadEmbedded(); err == nil && b.BinaryName != "" {
		name = b.BinaryName
	}
	return name + ".vm-autostart"
}

func alwaysOnDeps(ctx context.Context, prog string, lookupEnv func(string) (string, bool)) (macosrt.ReadinessDeps, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return macosrt.ReadinessDeps{}, fmt.Errorf("home directory: %w", err)
	}
	d := macosrt.ReadinessDeps{
		GOOS: runtime.GOOS, Home: home,
		Output: func(name string, args ...string) (string, error) {
			out, err := exec.CommandContext(ctx, name, args...).Output() //nolint:gosec // fixed read only commands from Readiness
			return string(out), err
		},
		Exists: func(path string) bool { _, err := os.Stat(path); return err == nil },
	}
	if path, err := vmruntime.DefaultPath(); err == nil && d.Exists(path) {
		d.VMJob, d.VMJobFix = autostartLabel(), vmCommand(prog, "autostart on", lookupEnv)
	}
	return d, nil
}

// runDoctorAlwaysOn is "doctor --always-on": what stops this Mac coming back after a power cut.
func runDoctorAlwaysOn(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" doctor --always-on", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	deps, err := alwaysOnDeps(context.Background(), prog, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s doctor: %v\n", prog, err)
		return vmExitFail
	}
	rep := systemDoctorResource{OK: true}
	for _, r := range macosrt.Readiness(deps) {
		rep.Checks = append(rep.Checks, doctorCheckResource{Code: r.Code, Name: r.Name, Group: "macos",
			Status: r.Status, Message: r.Message, Fix: r.Fix})
	}
	if *asJSON {
		if err := writeJSONValue(stdout, rep); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return vmExitFail
		}
		return exitOK
	}
	printSystemDoctorHuman(stdout, prog, rep)
	return exitOK
}
