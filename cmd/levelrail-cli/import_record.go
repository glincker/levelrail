package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/platformimport"
)

// runImportRecord writes redacted response fixtures from a source platform. It needs no control plane.
func runImportRecord(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f1fef0948ea2
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, importRecordUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	platform, rest := args[0], args[1:]
	if strings.HasPrefix(platform, "-") {
		platform, rest = "", args
	}
	var f importPlatformFlags
	var out, keep string
	fs := flag.NewFlagSet(prog+" import record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importRecordUsage(prog)) }
	fs.StringVar(&f.url, "url", "", "source platform base URL")
	fs.StringVar(&out, "out", "", "empty or new directory for the fixtures")
	fs.StringVar(&keep, "keep-field", "", "comma-separated field names allowed to appear as written")
	fs.StringVar(&f.token, "token", "", "source platform token (prefer "+envImportSourceToken+" or --token-stdin)")
	fs.BoolVar(&f.tokenStdin, "token-stdin", false, "read the source token from the first line of stdin")
	fs.StringVar(&f.team, "team", "", "Vercel team id or slug")
	fs.BoolVar(&f.insecure, "insecure-tls", false, "skip TLS verification of the source")
	fs.BoolVar(&f.allowPrivate, "allow-private", false, "allow a private-network source")
	fs.BoolVar(&f.allowLoopback, "allow-loopback", false, "allow a loopback source")
	fs.BoolVar(&f.jsonOut, "json", false, "print the manifest as JSON")
	if err := fs.Parse(rest); err != nil {
		return exitUsage
	}
	if platform == "" {
		_, _ = fmt.Fprintf(stderr, "%s: a source platform is required\n\n%s", prog, importRecordUsage(prog))
		return exitUsage
	}
	if out == "" {
		_, _ = fmt.Fprintf(stderr, "%s: --out is required\n", prog)
		return exitUsage
	}
	if f.url == "" && platform != "heroku" && platform != "vercel" && platform != "render" {
		_, _ = fmt.Fprintf(stderr, "%s: --url is required\n", prog)
		return exitUsage
	}
	if f.url == "" && platform == "vercel" {
		f.url = platformimport.DefaultVercelURL
	}
	token, code, ok := resolveSourceToken(prog, f, stdin, stderr, lookupEnv)
	if !ok {
		return code
	}
	opts := platformimport.RecordOptions{Client: platformimport.ClientOptions{
		Policy: platformimport.NetworkPolicy{AllowPrivate: f.allowPrivate, AllowLoopback: f.allowLoopback}, Insecure: f.insecure, Team: f.team}}
	for _, k := range strings.Split(keep, ",") {
		if k = strings.TrimSpace(k); k != "" {
			opts.KeepFields = append(opts.KeepFields, k)
		}
	}
	man, err := platformimport.Record(context.Background(), platformimport.Platform(platform), f.url, token, out, opts)
	if man == nil {
		return reportError(stdout, stderr, f.jsonOut, fmt.Errorf("record %s: %w", platform, safeRecordError(err)))
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: the read stopped early, the recording is incomplete: %v\n", prog, safeRecordError(err))
	}
	if f.jsonOut {
		if werr := writeJSONValue(stdout, man); werr != nil {
			_, _ = fmt.Fprintln(stderr, werr)
			return exitNetwork
		}
	} else {
		_, _ = fmt.Fprintf(stdout, "Wrote %d fixture files to %s (%d field names withheld, %d replies skipped).\nRead every file before you share it.\n", len(man.Files), out, man.WithheldKeys, man.Skipped)
	}
	if err != nil {
		return exitCheckFailed
	}
	return exitOK
}

func importRecordUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s import record coolify|dokploy|caprover|heroku|vercel|render --url URL --out DIR [flags]

Reads a source platform (read-only) with your token and writes redacted
response fixtures into DIR. Every value and every unrecognized field name is
replaced unless it is on a fixed safe list. The token is never written.
Nothing is sent anywhere but to the source. Needs no control plane.

The source token is read from %[2]s, --token-stdin or --token.

Flags:
  --url string          source base URL (Heroku, Vercel and Render default to their public API)
  --out DIR             empty or new directory, existing files are never overwritten
  --keep-field string   comma-separated field names to keep as written (check them first)
  --team string         Vercel only: team id or slug
  --insecure-tls        skip TLS verification of the source
  --allow-private       allow a private-network source
  --allow-loopback      allow a loopback source
  --token-stdin         read the source token from stdin
  --json                print the manifest as JSON

APP_IMPORT_RECORD_MAX_BYTES (default 4 MiB) and APP_IMPORT_RECORD_SAMPLES
(default 3) bound the output.
`, prog, envImportSourceToken)
}

// runImportGap compares a recording with what this build of the importer reads. It is offline.
func runImportGap(prog string, args []string, stdout, stderr io.Writer) int {
	var dir string
	jsonOut, help := false, false
	for _, a := range args {
		switch {
		case a == "--json":
			jsonOut = true
		case a == "-h" || a == "--help" || a == "help":
			help = true
		case dir == "" && !strings.HasPrefix(a, "-"):
			dir = a
		case strings.HasPrefix(a, "-"):
			_, _ = fmt.Fprintf(stderr, "%s: flag provided but not defined: -%s\n", prog, strings.TrimLeft(a, "-"))
			return exitUsage
		default:
			_, _ = fmt.Fprintf(stderr, "%s: unexpected argument %q\n", prog, a)
			return exitUsage
		}
	}
	usage := fmt.Sprintf("Usage:\n  %s import gap DIR [--json]\n\nCompares the fixtures written by \"import record\" with what the importer reads:\nfields ignored, missing or of an unexpected type. Offline.\n", prog)
	if help {
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	}
	if dir == "" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	rep, err := platformimport.Gaps(dir)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("gap report: %w", err))
	}
	if jsonOut {
		if err := writeJSONValue(stdout, rep); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitNetwork
		}
		return exitOK
	}
	_, _ = fmt.Fprint(stdout, rep.Text())
	return exitOK
}

// safeRecordError keeps source reply bodies and addresses out of text a user may share with the recording.
func safeRecordError(err error) error {
	var api *platformimport.APIError
	if errors.As(err, &api) {
		return fmt.Errorf("source returned HTTP %d", api.Status)
	}
	var transport *url.Error
	if errors.As(err, &transport) {
		return errors.New("the source could not be reached")
	}
	return err
}
