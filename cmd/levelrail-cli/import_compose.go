package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
)

// runImportCompose is "import compose": it forwards to the compose source of "import apps".
func runImportCompose(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 64978b77000c
	fs := flag.NewFlagSet(prog+" import compose", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var file, project, apiURL, profile, collision, databases string
	var dryRun, jsonOut bool
	fs.StringVar(&file, "file", "", "compose file to import (- for stdin)")
	fs.StringVar(&project, "project", "", "target project, created when missing")
	fs.BoolVar(&dryRun, "dry-run", false, "list what would be created and what cannot be mapped, create nothing")
	fs.StringVar(&collision, "collision", "suffix", "name collision handling: suffix or skip")
	fs.StringVar(&databases, "databases", "managed", "database services: managed creates them empty and links the apps, skip leaves them out")
	fs.StringVar(&apiURL, "api-url", "", "control plane API base URL")
	fs.StringVar(&profile, "profile", "", "named credentials profile for the control plane")
	fs.BoolVar(&jsonOut, "json", false, "print JSON")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, `Usage:
  %[1]s import compose --file F --project P [--dry-run]

Each service with an image becomes an app. A postgres, mysql, mariadb, redis or
mongo service becomes a managed database, created empty and linked to the apps
that point at it (--databases=skip leaves it out). Apps are staged stopped and
not routed; no data is copied and no other file is read.

Flags:
`, prog)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if file == "" || project == "" || fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: import compose needs --file and --project\n", prog)
		return exitUsage
	}
	mode := "--apply"
	if dryRun {
		mode = "--plan"
	}
	fwd := []string{"--from", "compose", "--snapshot", file, "--project", project, "--collision", collision, "--databases", databases, mode}
	if apiURL != "" {
		fwd = append(fwd, "--api-url", apiURL)
	}
	if profile != "" {
		fwd = append(fwd, "--profile", profile)
	}
	if jsonOut {
		fwd = append(fwd, "--json")
	}
	return runImportApps(prog, fwd, stdin, stdout, stderr, lookupEnv)
}
