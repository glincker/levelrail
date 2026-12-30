package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/localenv"
)

// Tests replace this; production runs the docker command, or podman where there is none.
var pullDocker = func() (localenv.DockerFunc, error) {
	cli, err := dockerCLI()
	if err != nil {
		if podman, perr := exec.LookPath("podman"); perr == nil {
			cli, err = podman, nil
		}
	}
	if err != nil {
		return nil, macNoDocker(err, runtime.GOOS, os.LookupEnv)
	}
	return func(ctx context.Context, env []string, stdin io.Reader, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, cli, args...) //nolint:gosec // docker or podman from PATH, argv built from checked values
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdin = stdin
		var out, errOut strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("docker %s: %w", args[0], engineReason([]byte(errOut.String()), err))
		}
		return out.String(), nil
	}, nil
}

func runDatabasesPull(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: f90ed36b2854
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases pull", "print the container name and URL as JSON", stderr)
	var targetID string
	var masked, raw, latest bool
	var wait time.Duration
	var port int
	fs.BoolVar(&masked, "masked", false, "apply the database's masking rules to the local copy (the default)")
	fs.BoolVar(&raw, "raw", false, "copy the real data without masking")
	fs.BoolVar(&latest, "latest", false, "use the newest succeeded backup without taking a new one")
	fs.StringVar(&targetID, "target", "", "backup target id for the fresh backup (default: the only configured target)")
	fs.DurationVar(&wait, "wait", 0, "how long to wait for the fresh backup (default: "+exportWaitEnv+" env var, then 15m)")
	fs.IntVar(&port, "port", 0, "loopback port for the local database (default: Docker picks one)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesPullUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fillName(fs, stderr, prog, "databases pull", "a database name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: databases pull requires exactly one database name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]
	if port < 0 || port > 65535 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--port must be between 0 and 65535"))
	}
	if wait <= 0 {
		wait = durationFromEnv(lookupEnv, exportWaitEnv, exportWaitFallback)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// Ctrl-C must reach the cleanup below: the temp dump and the local container hold real data.
	ctx, stop := interruptContext()
	defer stop()

	db, err := client.GetDatabase(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get database %q: %w", name, err))
	}
	if err := localenv.CheckPull(name, db.Engine, db.Version); err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err))
	}
	if masked && raw {
		return reportError(stdout, stderr, jsonOut, newValidationError("--masked and --raw cannot be used together"))
	}
	// Unmasked data lands on this machine only when --raw asks for it.
	var rules []dbmask.Rule
	if !raw {
		if !dbmask.Supported(db.Engine) {
			return reportError(stdout, stderr, jsonOut, newValidationError("masking is not available for %s; pass --raw to copy the real data", db.Engine))
		}
		m, err := client.GetDatabaseMasking(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read masking rules of %q: %w", name, err))
		}
		if len(m.Rules) == 0 {
			return reportError(stdout, stderr, jsonOut, newValidationError("%q has no masking rules; set them with \"%s databases masking set\", or pass --raw to copy the real data", name, prog))
		}
		for _, r := range m.Rules {
			rules = append(rules, dbmask.Rule{Schema: r.Schema, Table: r.Table, Column: r.Column, Transform: r.Transform, Value: r.Value})
		}
	}
	docker, err := pullDocker()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	historyID, err := pickExportBackup(ctx, client, prog, name, targetID, latest, wait, exportPollInterval(lookupEnv), stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	tmp, err := os.CreateTemp("", ".pull-*")
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create a temp file: %w", err))
	}
	defer func() { _ = tmp.Close(); _ = os.Remove(tmp.Name()) }()
	if err := errors.Join(tmp.Chmod(0o600), protectSecretFile(tmp)); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restrict dump file mode: %w", err))
	}
	_, _ = fmt.Fprintf(stderr, "downloading backup %s of database %q\n", historyID, name)
	if _, err := client.DownloadBackupTo(ctx, name, historyID, tmp); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("download backup %q of database %q: %w", historyID, name, err))
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rewind the dump: %w", err))
	}
	_, _ = fmt.Fprintf(stderr, "starting a local %s %s container\n", db.Engine, db.Version)
	res, err := localenv.Pull(ctx, docker, localenv.PullRequest{
		Name: name, Engine: db.Engine, Version: db.Version, Dump: tmp, Masking: rules, Port: port,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("pull database %q: %w", name, err))
	}
	if jsonOut {
		if err := renderResult(stdout, "json", "", res, func() {}); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		return exitOK
	}
	_, _ = fmt.Fprintf(stdout, "%s\n", res.URL)
	if len(res.Masked) > 0 {
		_, _ = fmt.Fprintln(stderr, res.Masked.Summary())
	}
	_, _ = fmt.Fprintf(stderr, "local container %s, remove it with: docker rm -f -v %s\n", res.Container, res.Container)
	return exitOK
}

func databasesPullUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases pull <name> [--raw] [--latest] [--port N] [flags]

Copies a postgres, mysql or mariadb database into a new local Docker container
and prints its URL. A new backup is taken first unless --latest is given.
The source database is never changed. The copy is masked with the database's
masking rules (postgres); --raw copies the real data instead, and is required
without rules or for mysql and mariadb. Encrypted dumps cannot be pulled.

Flags:
  --masked           apply the database's masking rules (the default)
  --raw              copy the real data without masking
  --latest           use the newest succeeded backup
  --target string    backup target id for the fresh backup
  --wait duration    how long to wait for the fresh backup (default: %[5]s env var, then 15m)
  --port int         loopback port for the local database
  --json             print the container name and URL as JSON
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read (overrides APP_PROFILE, default "default")
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exportWaitEnv)
}
