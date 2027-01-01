package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runComposeDoctor is "compose doctor FILE": each problem in a file with the fixes to choose from.
func runComposeDoctor(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c546b765b743
	var profiles stringList
	cmd, code, ok := parseComposeCmd(prog, "compose doctor", "compose doctor FILE [--profile-name P]", args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.Var(&profiles, "profile-name", "compose profile to enable (repeatable)")
	})
	if !ok {
		return code
	}
	data, err := readComposeFile(cmd.args[0])
	if err != nil {
		return reportError(stdout, stderr, cmd.json, err)
	}
	res, err := cmd.client.PreviewCompose(context.Background(), data, profiles, "", nil)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("compose doctor: %w", err))
	}
	code = renderCompose(stdout, stderr, cmd, res, func() { printComposeDoctor(stdout, res) })
	if code == exitOK && composeDoctorFails(res) {
		return exitValidation
	}
	return code
}

func composeDoctorFails(res apiclient.ComposePreview) bool {
	for _, f := range res.Findings {
		if f.Blocking {
			return true
		}
	}
	return !res.Valid
}

func printComposeDoctor(out io.Writer, res apiclient.ComposePreview) {
	for _, f := range res.Findings {
		level := "warning"
		if f.Blocking {
			level = "blocking"
		}
		_, _ = fmt.Fprintf(out, "%s [%s] %s: %s\n", level, f.Code, orDash(f.Service), f.Message)
		for _, fix := range f.Fixes {
			_, _ = fmt.Fprintf(out, "  fix %s: %s\n", fix.ID, fix.Label)
		}
	}
	if len(res.Findings) > 0 {
		return
	}
	// The doctor has no finding for this file, so show why the preview refused it.
	for _, e := range res.Errors {
		_, _ = fmt.Fprintf(out, "error: %s\n", e)
	}
	if res.Valid {
		_, _ = fmt.Fprintln(out, "no problems found")
	}
}
