package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"sort"
	"strings"
	"syscall"

	"github.com/glincker/levelrail/internal/apiclient"
)

const settingEnvRunAllowSecrets = "env_run_allow_secrets" //nolint:gosec // a setting name, not a credential

// envRunParentEnv and envRunStdin are variables so tests can fake the parent process.
var (
	envRunParentEnv           = os.Environ
	envRunStdin     io.Reader = os.Stdin
)

var envRunNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// envRunKept is the only part of the parent environment a scrubbed child inherits.
var envRunKept = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "LOGNAME": true, "LANG": true, "TERM": true, "TMPDIR": true, "SHELL": true,
	"SYSTEMROOT": true, "SYSTEMDRIVE": true, "WINDIR": true, "COMSPEC": true, "PATHEXT": true, "TEMP": true, "TMP": true,
	"USERPROFILE": true, "USERNAME": true, "APPDATA": true, "LOCALAPPDATA": true, "PROGRAMDATA": true, "PROGRAMFILES": true,
	"HOMEDRIVE": true, "HOMEPATH": true,
}

// envRunReserved names a server must not set: they redirect how the child loads code.
func envRunReserved(upper string) bool {
	return upper == "PATH" || upper == "BASH_ENV" || upper == "ENV" || strings.HasPrefix(upper, "LD_") || strings.HasPrefix(upper, "DYLD_")
}

// envRunCLIOwned names the CLI's own credential and config variables, which a child never receives.
func envRunCLIOwned(upper string) bool {
	return strings.HasPrefix(upper, "LEVELRAIL_") || strings.HasPrefix(upper, "APP_")
}

// scrubbedParentEnv returns the parent variables the child may inherit; keepAll still drops the CLI's own.
func scrubbedParentEnv(parent []string, keepAll bool) map[string]string {
	out := map[string]string{}
	for _, kv := range parent {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			continue
		}
		upper := strings.ToUpper(k)
		if envRunCLIOwned(upper) {
			continue
		}
		if keepAll || envRunKept[upper] || strings.HasPrefix(upper, "LC_") {
			out[k] = v
		}
	}
	return out
}

type envRunSkips struct{ invalid, reserved, nul int }

// mergeServerEnv lets validated server variables override the parent set; names and values are untrusted.
func mergeServerEnv(base map[string]string, server map[string]string) (skips envRunSkips) {
	for k, v := range server {
		switch {
		case !envRunNameRE.MatchString(k):
			skips.invalid++
		case envRunReserved(strings.ToUpper(k)):
			skips.reserved++
		case strings.ContainsRune(v, 0):
			skips.nul++
		default:
			for existing := range base {
				if strings.EqualFold(existing, k) {
					delete(base, existing)
				}
			}
			base[k] = v
		}
	}
	return skips
}

func envRunUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s env run <app> [--include-secrets] [--with-databases] [--branch NAME] [--yes] [--keep-env] [--verbose] [flags] -- <command> [args...]
  %[1]s env run --enable-secrets | --disable-secrets

Runs a local command with the app's variables in its environment. Nothing is
written to disk and no value reaches argv. Without --include-secrets only plain
variables are passed; secret and masked ones are withheld. --include-secrets
needs the setting turned on once with "%[1]s env run --enable-secrets", then
asks for your password like env pull does.

--with-databases opens a port on 127.0.0.1 for each database the app uses,
points the app's variables at those ports and closes them when the command
ends. It needs the same access as "%[1]s databases tunnel". --branch NAME uses
that database branch instead of the original (repeat it for more databases)
and turns --with-databases on. A protected or production environment asks
first; --yes answers for scripts.

The child gets a small allow-list of your environment (PATH, HOME, USER, LANG,
LC_*, TERM, TMPDIR, SHELL and the Windows system set), never the CLI's own
LEVELRAIL_* and APP_* variables. --keep-env passes your whole environment
instead (still without the CLI's own variables), so every other credential in
your shell becomes readable by the command.
`, prog)
}

func splitAtDoubleDash(args []string) (before, cmd []string, found bool) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:], true
		}
	}
	return args, nil, false
}

func runEnvRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	before, argv, hasDash := splitAtDoubleDash(args)
	for _, a := range before {
		if a == "-h" || a == "--help" {
			_, _ = fmt.Fprint(stdout, envRunUsage(prog))
			return exitOK
		}
		if a == "--enable-secrets" || a == "--disable-secrets" {
			return setEnvRunSecrets(prog, a == "--enable-secrets", stdout, stderr)
		}
		if a == "--json" || strings.HasPrefix(a, "--json=") || a == "-json" || a == "--output" || a == "-o" || strings.HasPrefix(a, "--output=") {
			_, _ = fmt.Fprintf(stderr, "%s: env run does not support --json or --output; the command owns stdout\n", prog)
			return exitUsage
		}
	}
	if !hasDash || len(argv) == 0 || argv[0] == "" {
		_, _ = fmt.Fprint(stderr, envRunUsage(prog))
		_, _ = fmt.Fprintf(stderr, "\n%s: env run needs -- followed by the command to run\n", prog)
		return exitUsage
	}
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "env run", "not supported for env run", stderr)
	var includeSecrets, keepEnv, verbose, withDatabases, yes bool
	var branches []string
	fs.BoolVar(&includeSecrets, "include-secrets", false, "also pass secret values (needs the env_run setting enabled first)")
	fs.BoolVar(&keepEnv, "keep-env", false, "pass your whole environment to the command, not just the allow-list")
	fs.BoolVar(&withDatabases, "with-databases", false, "open local ports for the app's databases and point its variables at them")
	fs.Func("branch", "use this database branch instead of the original (repeatable, turns on --with-databases)", func(v string) error {
		if strings.TrimSpace(v) == "" {
			return errors.New("needs a branch name")
		}
		branches, withDatabases = append(branches, v), true
		return nil
	})
	fs.BoolVar(&yes, "yes", false, "skip the question before using databases of a protected or production environment")
	fs.BoolVar(&verbose, "verbose", false, "print variable names and counts to stderr, never values")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, envRunUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, _, _, exitCode, ok := parseAPIFlags(fs, before, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, envRunUsage(prog))
		return exitUsage
	}
	app := fs.Arg(0)
	if includeSecrets && readSetting(prog, settingEnvRunAllowSecrets) != "true" {
		return reportError(stdout, stderr, false, newValidationError("--include-secrets is off; turn it on once with: %s env run --enable-secrets", prog))
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	server, withheld, closeDatabases, err := prepareRunEnv(ctx, client, withDatabases, envRunDBOptions{app: app, branches: branches, includeSecrets: includeSecrets, yes: yes}, stderr)
	if err != nil {
		return reportError(stdout, stderr, false, err)
	}
	defer closeDatabases()
	env := scrubbedParentEnv(envRunParentEnv(), keepEnv)
	skips := mergeServerEnv(env, server)
	if verbose {
		names := make([]string, 0, len(server))
		for k := range server {
			names = append(names, k)
		}
		sort.Strings(names)
		_, _ = fmt.Fprintf(stderr, "env run: %d variable(s) passed, %d withheld, %d skipped (invalid %d, reserved %d, bad value %d)\n",
			len(server)-skips.invalid-skips.reserved-skips.nul, withheld, skips.invalid+skips.reserved+skips.nul, skips.invalid, skips.reserved, skips.nul)
		_, _ = fmt.Fprintf(stderr, "env run: names: %s\n", strings.Join(names, " "))
	}
	return execWithEnv(argv, env, stdout, stderr, prog)
}

func setEnvRunSecrets(prog string, on bool, stdout, stderr io.Writer) int {
	value := ""
	if on {
		value = "true"
	}
	if err := writeSetting(prog, settingEnvRunAllowSecrets, value); err != nil {
		return reportError(stdout, stderr, false, err)
	}
	if on {
		_, _ = fmt.Fprintln(stdout, "env run --include-secrets is enabled")
	} else {
		_, _ = fmt.Fprintln(stdout, "env run --include-secrets is disabled")
	}
	return exitOK
}

// prepareRunEnv asks about production databases before any secret is exported, then opens the
// tunnels. Databases only a secret value names are found, and asked about, after the export.
func prepareRunEnv(ctx context.Context, client *Client, withDatabases bool, o envRunDBOptions, stderr io.Writer) (map[string]string, int, func(), error) {
	server, withheld, err := fetchRunEnv(ctx, client, o.app)
	if err != nil {
		return nil, 0, nil, err
	}
	var dbs []envRunDatabase
	if withDatabases {
		if dbs, err = planRunDatabases(ctx, client, server, nil, o.includeSecrets, o, stderr); err != nil {
			return nil, 0, nil, err
		}
	}
	if o.includeSecrets {
		if err := addRevealedEnv(ctx, client, o.app, server, stderr); err != nil {
			return nil, 0, nil, err
		}
		withheld = 0
		if withDatabases {
			if dbs, err = planRunDatabases(ctx, client, server, dbs, false, o, stderr); err != nil {
				return nil, 0, nil, err
			}
		}
	}
	if !withDatabases {
		return server, withheld, func() {}, nil
	}
	stop, err := attachRunDatabases(ctx, client, server, dbs, o, stderr)
	return server, withheld, stop, err
}

// fetchRunEnv reads the app's plain variables; withheld counts what was not returned.
func fetchRunEnv(ctx context.Context, client *Client, app string) (map[string]string, int, error) {
	a, err := client.GetApp(ctx, app)
	if err != nil {
		return nil, 0, fmt.Errorf("get app %q: %w", app, err)
	}
	secretKeys, err := appSecretKeys(ctx, client, app, a.SecretEnv)
	if err != nil {
		return nil, 0, err
	}
	isSecret := map[string]bool{}
	for _, k := range secretKeys {
		isSecret[k] = true
	}
	out := map[string]string{}
	withheld := 0
	for k, v := range a.Env {
		if isSecret[k] || v == apiclient.MaskedEnvValue {
			withheld++
			continue
		}
		out[k] = v
	}
	return out, withheld + countMissingSecrets(secretKeys, a.Env), nil
}

// addRevealedEnv adds every real value to env, through the same call env pull uses.
func addRevealedEnv(ctx context.Context, client *Client, app string, env map[string]string, stderr io.Writer) error {
	text, err := exportRevealed(ctx, client, app, "dotenv", stderr)
	if err != nil {
		return err
	}
	for _, e := range parseEnvFileBytes([]byte(text)) {
		env[e.Key] = e.Value
	}
	return nil
}

func countMissingSecrets(secretKeys []string, env map[string]string) int {
	n := 0
	for _, k := range secretKeys {
		if _, in := env[k]; !in {
			n++
		}
	}
	return n
}

func execWithEnv(argv []string, env map[string]string, stdout, stderr io.Writer, prog string) int {
	list := make([]string, 0, len(env))
	for k, v := range env {
		list = append(list, k+"="+v)
	}
	// argv comes from the operator's own command line and runs without a shell, so it is the command they typed.
	cmd := exec.CommandContext(context.Background(), argv[0], argv[1:]...) //nolint:gosec // user supplied command, no shell, scrubbed environment
	cmd.Env = list
	cmd.Stdin, cmd.Stdout, cmd.Stderr = envRunStdin, stdout, stderr
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: cannot run %q: %v\n", prog, argv[0], errors.Unwrap(err))
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return 127
		}
		return 126
	}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case s := <-sigs:
				_ = cmd.Process.Signal(s)
			case <-done:
				return
			}
		}
	}()
	err := cmd.Wait()
	close(done)
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	}
	return 1
}
