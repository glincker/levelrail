package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runHostConfig(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1f27ba5a7bbf
	usage := hostConfigUsage(prog)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	sub := args[0]
	name := "host-config " + sub
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the result as JSON to stdout", stderr)
	var confirm, otp string
	var safe bool
	fs.BoolVar(&safe, "safe", false, "preview: print only the lines of a redacted file that can be copied by hand")
	fs.StringVar(&confirm, "confirm", "", "repeat the file path to restore it")
	fs.StringVar(&otp, "otp", "", "authenticator code, needed to restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, hostConfigUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want := map[string]int{"list": 0, "capture": 0, "files": 1, "preview": 2, "restore": 2}
	if n, known := want[sub]; !known || fs.NArg() != n {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		result any
		human  func()
		err    error
	)
	switch sub {
	case "list":
		var out []apiclient.HostConfigSnapshot
		out, err = client.ListHostConfigSnapshots(ctx)
		result, human = out, func() {
			for _, s := range out {
				_, _ = fmt.Fprintf(stdout, "%s  %s  %d files\n", s.ID, s.CreatedAt, s.Files)
			}
		}
	case "capture":
		var out apiclient.HostConfigCapture
		out, err = client.CaptureHostConfig(ctx)
		result, human = out, func() { _, _ = fmt.Fprintf(stdout, "%s, changed: %t\n", out.Snapshot.ID, out.Changed) }
	case "files":
		var out []apiclient.HostConfigFile
		out, err = client.ListHostConfigFiles(ctx, fs.Arg(0))
		result, human = out, func() {
			for _, f := range out {
				_, _ = fmt.Fprintf(stdout, "%s redacted=%t\n", f.Path, f.Redacted)
			}
		}
	case "preview":
		var out apiclient.HostConfigPreview
		out, err = client.PreviewHostConfigRestore(ctx, fs.Arg(0), fs.Arg(1))
		result, human = out, func() {
			if safe {
				for _, l := range out.SafeLines {
					_, _ = fmt.Fprintln(stdout, l)
				}
				return
			}
			for _, l := range out.Lines {
				_, _ = fmt.Fprintf(stdout, "%s %s\n", l.Op, l.Text)
			}
		}
	case "restore":
		err = stepUpHint(client.RestoreHostConfigFile(apiclient.WithStepUpOTP(ctx, otp), fs.Arg(0), fs.Arg(1), confirm))
		result, human = map[string]bool{"ok": true}, func() { _, _ = fmt.Fprintln(stdout, "restored; reload the service that reads this file") }
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, result, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func hostConfigUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s host-config list
  %[1]s host-config capture
  %[1]s host-config files <snapshot>
  %[1]s host-config preview <snapshot> <path> [--safe]
  %[1]s host-config restore <snapshot> <path> --confirm PATH --otp CODE
`, prog)
}
