package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/envrules"
)

func runAppsSecrets(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsSecretsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsSecretsUsage(prog))
		return exitOK
	case "list":
		return runAppsSecretsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runAppsSecretsSet(prog, args[1:], stdout, stderr, lookupEnv, os.Stdin)
	case "delete":
		return runAppsSecretsDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "expiry":
		return runAppsSecretsExpiry(prog, args[1:], stdout, stderr, lookupEnv)
	case "lock":
		return runAppsSecretsLock(prog, args[1:], stdout, stderr, lookupEnv)
	case "build-time":
		return runAppsSecretsBuildTime(prog, args[1:], stdout, stderr, lookupEnv)
	case "delivery":
		return runAppsSecretsDelivery(prog, args[1:], stdout, stderr, lookupEnv)
	case "scan":
		return runAppsSecretsScan(prog, args[1:], stdout, stderr, lookupEnv)
	case "leaks":
		return runAppsSecretsLeaks(prog, args[1:], stdout, stderr, lookupEnv)
	case "rotation":
		return runAppsSecretsRotation(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps secrets subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsSecretsUsage(prog))
		return exitUsage
	}
}

func appsSecretsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps secrets list <name> [flags]                          list an app's secret keys and their locked state
  %[1]s apps secrets set <name> <key> <value> [flags]              set (or rotate) one secret's value
  %[1]s apps secrets set <name> --env-file <path> [flags]           bulk-set every key in a .env-format file as a secret
  %[1]s apps secrets set <name> <key> --generate laravel|hex|base64  generate an app key, store it, never print it
  %[1]s apps secrets delete <name> <key> [--force] [flags]         delete a secret's value and stop injecting it
  %[1]s apps secrets lock <name> <key> --locked=true|false [flags]  toggle a secret's overwrite guard
  %[1]s apps secrets build-time <name> <key> --enabled=true|false [flags]  allow or deny a secret in app.yaml build.secrets
  %[1]s apps secrets delivery <name> [<key>] [--file=true|false]     deliver a secret as a file, or list those that are
  %[1]s apps secrets expiry <name> <key> --expires D|--clear [flags]  set or clear a secret's expiry date
  %[1]s apps secrets rotation <list|due|set|remove|rotate> ...      scheduled rotation policies
  %[1]s apps secrets leaks <name> [--all] [--dismiss ID] [flags]    list secrets seen in the app's own logs
  %[1]s apps secrets leaks <name> --replace ID --value-file PATH|- [flags]   replace a leaked secret, restart, close the finding when healthy

A secret you set is injected into the app's container from the next restart
on. Pass --apply to set to restart right away. If the key already exists as a
plain variable, set replaces that plain copy in the same call, so the app never
holds two copies.

Values are never returned: list shows key names and locked state only,
matching internal/api/secrets.go's own "never echo a value back" rule.

Run "%[1]s apps secrets <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsSecretsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets list", "print the secret keys as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets list <name> [flags]\n\nLists an app's secret keys and their locked state. Never a value.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps secrets list", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	keys, err := client.ListSecrets(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secrets for app %q: %w", name, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, keys, func() { printSecretKeysHuman(stdout, keys) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runAppsSecretsSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets set", "print the result as JSON to stdout and nothing else", stderr)
	var overwriteLocked bool
	var envFile string
	var apply, buildTime bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so the new value reaches the running container")
	fs.BoolVar(&buildTime, "build-time", false, "also enable the secret for app.yaml build.secrets (off by default); a Dockerfile can read it during the build")
	fs.BoolVar(&overwriteLocked, "force", false, "overwrite the value even if the key is locked, or let --generate replace an existing key")
	fs.StringVar(&envFile, "env-file", "", "bulk-set every key in this .env-format file as a secret, instead of a single key/value pair")
	var broker apiclient.AppBrokerRoute
	fs.StringVar(&broker.Name, "broker", "", "hold the key in a credential broker route of this name; the app only sees a placeholder. Pass - as the value to read it from stdin")
	fs.StringVar(&broker.Upstream, "upstream", "", "with --broker: https base URL the proxy may reach")
	fs.StringVar(&broker.Header, "header", "Authorization", "with --broker: header the proxy sets")
	fs.StringVar(&broker.ValuePrefix, "prefix", "", "with --broker: text put before the secret in the header, such as \"Bearer \"")
	fs.StringVar(&broker.BaseURLEnv, "base-url-env", "", "with --broker: env var that receives the proxy base URL")
	var generate string
	fs.StringVar(&generate, "generate", "", "generate a new random value instead of taking one: laravel, hex or base64. The value is never printed")
	var expires string
	fs.StringVar(&expires, "expires", "", "optional expiry for a single key as a date (2026-12-31), RFC3339 time or duration (90d, 12w)")
	retry := bindEnvRetryFlags(fs, lookupEnv)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets set <name> <key> <value> [--build-time] [flags]\n  %s apps secrets set <name> <key> <value> --broker <route> --upstream <url> [flags]\n  %s apps secrets set <name> --env-file <path> [--build-time] [flags]\n  %s apps secrets set <name> <key> --generate laravel|hex|base64 [flags]\n\nSets (or rotates) one secret's encrypted value, or every key in a\n.env-format file as its own secret. Values are never printed back.\n--build-time also allows app.yaml build.secrets to mount the secret.\n--broker keeps the key in a credential broker: <key> gets a placeholder.\nWith --broker a value of - is read from stdin, keeping it out of shell history.\nA stale env version caused only by other keys is retried (--retries, --no-retry, env LEVELRAIL_ENV_RETRIES).\n\nFlags:\n", prog, prog, prog, prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	brokered := broker.Name != "" || broker.Upstream != ""
	if brokered && (broker.Name == "" || broker.Upstream == "" || buildTime || envFile != "") {
		_, _ = fmt.Fprintf(stderr, "%s: apps secrets set --broker needs --upstream and cannot be combined with --build-time or --env-file\n", prog)
		return exitUsage
	}
	if generate != "" && (envFile != "" || brokered) {
		_, _ = fmt.Fprintf(stderr, "%s: apps secrets set --generate cannot be combined with --env-file or --broker\n", prog)
		return exitUsage
	}
	expiresAt := ""
	if expires != "" {
		if envFile != "" || brokered {
			_, _ = fmt.Fprintf(stderr, "%s: apps secrets set --expires applies to a single key and cannot be combined with --env-file or --broker\n", prog)
			return exitUsage
		}
		v, err := parseExpiresFlag(expires, time.Now())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
		}
		expiresAt = v
	}
	if envFile != "" {
		rest, ok := requireArgs(fs, stderr, prog, "apps secrets set", "an app name", 1)
		if !ok {
			return exitUsage
		}
		code := runAppsSecretsSetEnvFile(client, prog, rest[0], envFile, overwriteLocked, buildTime, *retry, of, stdout, stderr)
		if code == exitOK {
			code = afterConfigWrite(context.Background(), client, prog, rest[0], apply, noteWriter(stdout, stderr), stderr)
		}
		return code
	}

	want, wantArgs := "an app name, a key, and a value", 3
	if generate != "" {
		want, wantArgs = "an app name and a key, with no value", 2
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps secrets set", want, wantArgs)
	if !ok {
		return exitUsage
	}
	name, key := rest[0], rest[1]
	var value string
	var ver *envVersionTracker
	if generate == "" {
		value = rest[2]
	} else {
		v, err := generateSecretValue(generate)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		value = v
		ver, err = checkGeneratedKey(context.Background(), client, name, key, overwriteLocked)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	if brokered {
		if value == "-" {
			b, err := io.ReadAll(io.LimitReader(stdin, maxStdinSecretBytes+1))
			if err != nil || len(b) > maxStdinSecretBytes {
				return reportError(stdout, stderr, jsonOut, newValidationError("read the secret value from stdin failed or it is over %d bytes", maxStdinSecretBytes))
			}
			value = strings.TrimRight(string(b), "\r\n")
		}
		return runAppsSecretsSetBrokered(client, prog, name, key, value, overwriteLocked, apply, broker, of, stdout, stderr)
	}

	var replaced bool
	var err error
	if generate != "" && !overwriteLocked {
		err = createGeneratedSecret(context.Background(), client, name, key, value, buildTime)
	} else {
		replaced, err = setSecretMaybeBuildTime(client, prog, name, key, value, overwriteLocked, buildTime, ver, *retry)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set secret %q for app %q: %w", key, name, err))
	}
	if generate == "" {
		printValueHints(context.Background(), client, name, key, value, stderr)
	}
	if expiresAt != "" {
		if err := client.SetSecretExpiry(context.Background(), name, key, expiresAt); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("secret %q was set but its expiry failed: %w", key, err))
		}
	}
	result := map[string]any{"app": name, "key": key, "set": true, "replaced_plain": replaced}
	if expiresAt != "" {
		result["expires_at"] = expiresAt
	}
	if code := writeResult(stdout, stderr, of, result, func() { printSecretSet(stdout, key, name, replaced) }); code != exitOK {
		return code
	}
	return afterConfigWrite(context.Background(), client, prog, name, apply, noteWriter(stdout, stderr), stderr)
}

// generateSecretValue returns a new app key in the named format.
func generateSecretValue(format string) (string, error) {
	size := map[string]int{"laravel": 32, "hex": 64, "base64": 48}[format]
	if size == 0 {
		return "", newValidationError("--generate takes laravel, hex or base64, not %q", format)
	}
	b := make([]byte, size)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate secret value: %w", err)
	}
	switch format {
	case "hex":
		return hex.EncodeToString(b), nil
	case "laravel":
		return "base64:" + base64.StdEncoding.EncodeToString(b), nil
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// checkGeneratedKey refuses to replace a value the app already has, unless force.
// It returns the app it read, which a forced write uses to notice a key that changed in between.
func checkGeneratedKey(ctx context.Context, client *Client, name, key string, force bool) (*envVersionTracker, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("get app %q: %w", name, err)
	}
	ver := &envVersionTracker{app: app, known: true}
	if force {
		return ver, nil
	}
	keys, err := client.ListSecrets(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("list secrets for app %q: %w", name, err)
	}
	_, plain := app.Env[key]
	_, vault := app.VaultEnv[key]
	if plain || vault || slices.ContainsFunc(keys, func(k apiclient.SecretKeyResource) bool { return k.Key == key }) {
		return nil, generatedKeyExistsError(name, key)
	}
	return ver, nil
}

func generatedKeyExistsError(name, key string) error {
	return newValidationError("app %q already has %q: not replaced. Pass --force to overwrite it, which invalidates anything signed or encrypted with the old value", name, key)
}

// createGeneratedSecret stores a generated key only if the server still has no value for it, so a
// value saved after checkGeneratedKey is kept. It never retries and never replaces a plain copy.
func createGeneratedSecret(ctx context.Context, client *Client, name, key, value string, buildTime bool) error {
	var bt *bool
	if buildTime {
		bt = &buildTime
	}
	err := client.CreateSecret(ctx, name, key, value, bt)
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && apiErr.Code == apiclient.SecretExistsCode {
		return generatedKeyExistsError(name, key)
	}
	return err
}

func runAppsSecretsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets delete", "print the result as JSON to stdout and nothing else", stderr)
	var force, apply bool
	fs.BoolVar(&force, "force", false, "delete the value even if the key is locked")
	fs.BoolVar(&apply, "apply", false, "restart the app now so the removal reaches the running container")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets delete <name> <key> [flags]\n\nDeletes a secret's stored value and stops declaring the key as\nsecret-backed, so it is no longer injected.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps secrets delete", "an app name and a key", 2)
	if !ok {
		return exitUsage
	}
	name, key := rest[0], rest[1]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.DeleteSecret(context.Background(), name, key, force); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete secret %q for app %q: %w", key, name, err))
	}
	code := writeResult(stdout, stderr, of, map[string]any{"app": name, "key": key, "deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "secret %q deleted for app %q\n", key, name)
	})
	if code != exitOK {
		return code
	}
	// Keep stdout to the one result object when output is structured.
	notes := noteWriter(stdout, stderr)
	return afterConfigWrite(context.Background(), client, prog, name, apply, notes, stderr)
}

func printSecretSet(w io.Writer, key, app string, replaced bool) {
	if replaced {
		_, _ = fmt.Fprintf(w, "secret %q set for app %q (replaced plain env value)\n", key, app)
		return
	}
	_, _ = fmt.Fprintf(w, "secret %q set for app %q\n", key, app)
}

// printValueHints warns about a stored value that will likely fail at run time, never printing it.
func printValueHints(ctx context.Context, client *Client, app, key, value string, stderr io.Writer) {
	hints := envrules.Hints(key, value, nil)
	if slices.ContainsFunc(hints, func(i envrules.Issue) bool { return i.Code == envrules.CodeLoopback }) {
		var hosts []string
		// Best effort: without the connection list the warning just names no host.
		if conns, err := client.ListAppConnections(ctx, app); err == nil {
			for _, c := range conns {
				if !slices.Contains(hosts, c.Host) {
					hosts = append(hosts, c.Host)
				}
			}
		}
		hints = envrules.Hints(key, value, hosts)
	}
	printEnvWarnings(stderr, hints)
}

// Only key names are printed, never values.
func runAppsSecretsSetEnvFile(client *Client, prog, name, path string, overwriteLocked, buildTime bool, rt envRetry, of outputFlags, stdout, stderr io.Writer) int {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied local path, same trust boundary as every other --file flag in this CLI
	if err != nil {
		return reportError(stdout, stderr, structuredOutput, newValidationError("read env file %q: %v", path, err))
	}

	entries := parseEnvFileBytes(data)
	if len(entries) == 0 {
		return writeResult(stdout, stderr, of, map[string]any{"app": name, "set": []string{}, "failed": []string{}}, func() {
			_, _ = fmt.Fprintf(stdout, "no keys found in %q, nothing set\n", path)
		})
	}

	setKeys, failedKeys := []string{}, []string{}
	ver := &envVersionTracker{}
	for _, entry := range entries {
		replaced, err := setSecretMaybeBuildTime(client, prog, name, entry.Key, entry.Value, overwriteLocked, buildTime, ver, rt)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "secret %q for app %q: %v\n", entry.Key, name, err)
			failedKeys = append(failedKeys, entry.Key)
			continue
		}
		setKeys = append(setKeys, entry.Key)
		printSecretSet(noteWriter(stdout, stderr), entry.Key, name, replaced)
		printValueHints(context.Background(), client, name, entry.Key, entry.Value, stderr)
	}
	code := writeResult(stdout, stderr, of, map[string]any{"app": name, "set": setKeys, "failed": failedKeys}, func() {})
	if len(failedKeys) > 0 {
		_, _ = fmt.Fprintf(stderr, "%d of %d secret(s) failed: %s\n", len(failedKeys), len(entries), strings.Join(failedKeys, ", "))
		return exitAPIError
	}
	return code
}

// envVersionTracker carries the app as last read across a batch, so each write starts from the previous version.
type envVersionTracker struct {
	app   apiclient.AppResource
	known bool
}

// secretSetDualHomeMsg is the server's 409 text when a plan would hold a key as plain and secret.
const secretSetDualHomeMsg = "both a plain and a secret value"

// setSecretMaybeBuildTime reports whether a plain copy of the key was replaced. A key that is
// plain env goes through the atomic PUT replace, because an apply plan may not name one key twice.
// build_time is only sent when --build-time was given, so a plain set never changes build access.
func setSecretMaybeBuildTime(client *Client, prog, name, key, value string, overwriteLocked, buildTime bool, ver *envVersionTracker, rt envRetry) (bool, error) {
	ctx := context.Background()
	if ver == nil {
		ver = &envVersionTracker{}
	}
	if !ver.known {
		app, err := client.GetApp(ctx, name)
		if err != nil {
			return false, fmt.Errorf("get app %q: %w", name, err)
		}
		ver.app, ver.known = app, true
	}
	var bt *bool
	if buildTime {
		bt = &buildTime
	}
	if _, plain := ver.app.Env[key]; plain {
		return replacePlainWithSecret(ctx, client, name, key, value, overwriteLocked, bt, ver)
	}
	if buildTime {
		ver.known = false
		return false, client.SetSecretWithBuildTime(ctx, name, key, value, overwriteLocked, true)
	}
	res, err := sendEnvPlan(ctx, client, prog, name, ver.app, apiclient.EnvApplyRequest{SecretSet: map[string]string{key: value}, OverwriteLocked: overwriteLocked}, rt)
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && strings.Contains(apiErr.Message, secretSetDualHomeMsg) {
		return replacePlainWithSecret(ctx, client, name, key, value, overwriteLocked, bt, ver)
	}
	if err != nil {
		return false, err
	}
	ver.app.EnvVersion = res.EnvVersion
	ver.app.SecretEnv = append(slices.Clone(ver.app.SecretEnv), key)
	return false, nil
}

// maxStdinSecretBytes bounds a value piped on stdin, far above any API key or token.
const maxStdinSecretBytes = 64 << 10

// runAppsSecretsSetBrokered stores the key undeclared, so the app never receives it, then saves the route whose
// placeholder takes the key's env name. An existing key is only rotated behind a route that already holds it.
func runAppsSecretsSetBrokered(client *Client, prog, name, key, value string, overwriteLocked, apply bool, route apiclient.AppBrokerRoute, of outputFlags, stdout, stderr io.Writer) int {
	ctx := context.Background()
	if value == "" {
		return reportError(stdout, stderr, structuredOutput, newValidationError("the secret value is empty"))
	}
	keys, err := client.ListSecrets(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, structuredOutput, fmt.Errorf("list secrets for app %q: %w", name, err))
	}
	existed := slices.ContainsFunc(keys, func(k secretKeyResource) bool { return k.Key == key })
	if existed {
		routes, err := client.ListAppBrokers(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, structuredOutput, fmt.Errorf("list credential brokers for app %q: %w", name, err))
		}
		held := slices.ContainsFunc(routes.Routes, func(r apiclient.AppBrokerRoute) bool {
			return r.Name == route.Name && r.Upstream == route.Upstream && r.SecretName == key
		})
		if !held {
			_, _ = fmt.Fprintf(stderr, "%s: secret %q already exists and no route %q to %s holds it; add the route with apps broker set first, so the stored value is not replaced before a route is known good\n", prog, key, route.Name, route.Upstream)
			return exitUsage
		}
	}
	if err := client.SetSecretUndeclared(ctx, name, key, value, overwriteLocked); err != nil {
		return reportError(stdout, stderr, structuredOutput, fmt.Errorf("set secret %q for app %q: %w", key, name, err))
	}
	route.SecretName, route.KeyEnv = key, key
	if _, err := client.SetAppBroker(ctx, name, route); err != nil {
		if !existed {
			if derr := client.DeleteSecret(ctx, name, key, true); derr != nil {
				_, _ = fmt.Fprintf(stderr, "%s: secret %q is stored undeclared but could not be removed: %v\n", prog, key, derr)
			}
		}
		return reportError(stdout, stderr, structuredOutput, fmt.Errorf("set credential broker %q for app %q: %w", route.Name, name, err))
	}
	result := map[string]any{"app": name, "key": key, "set": true, "broker": route.Name}
	if code := writeResult(stdout, stderr, of, result, func() {
		printSecretSet(stdout, key, name, false)
		_, _ = fmt.Fprintf(stdout, "route %q holds %q, the app sees a placeholder\n", route.Name, key)
	}); code != exitOK {
		return code
	}
	printValueHints(ctx, client, name, key, value, stderr)
	return afterConfigWrite(ctx, client, prog, name, apply, noteWriter(stdout, stderr), stderr)
}

func replacePlainWithSecret(ctx context.Context, client *Client, name, key, value string, overwriteLocked bool, buildTime *bool, ver *envVersionTracker) (bool, error) {
	ver.known = false
	return client.SetSecretReplacing(ctx, name, key, value, overwriteLocked, buildTime)
}

func runAppsSecretsBuildTime(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets build-time", "print the result as JSON to stdout and nothing else", stderr)
	var enabled bool
	fs.BoolVar(&enabled, "enabled", true, "true to let app.yaml build.secrets mount the key, false to deny it again")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets build-time <name> <key> [--enabled=true|false] [flags]\n\nAllows or denies a secret in app.yaml build.secrets. Off by default. An enabled\nsecret can be read by anyone who can change the Dockerfile.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps secrets build-time", "an app name and a key", 2)
	if !ok {
		return exitUsage
	}
	name, key := rest[0], rest[1]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.SetSecretBuildTime(context.Background(), name, key, enabled); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set build-time access for secret %q on app %q: %w", key, name, err))
	}
	state := "enabled"
	if !enabled {
		state = "disabled"
	}
	return writeResult(stdout, stderr, of, map[string]any{"app": name, "key": key, "build_time": enabled}, func() {
		_, _ = fmt.Fprintf(stdout, "secret %q on app %q %s for build use\n", key, name, state)
	})
}

func runAppsSecretsLock(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets lock", "print the result as JSON to stdout and nothing else", stderr)
	var locked bool
	fs.BoolVar(&locked, "locked", true, "true to lock the key against overwrite, false to unlock it")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets lock <name> <key> [--locked=true|false] [flags]\n\nToggles a secret's accidental-overwrite guard. Reversible either\ndirection, not a permanent write-once marker.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "apps secrets lock", "an app name and a key", 2)
	if !ok {
		return exitUsage
	}
	name, key := rest[0], rest[1]

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if err := client.SetSecretLock(context.Background(), name, key, locked); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set lock for secret %q on app %q: %w", key, name, err))
	}
	state := "locked"
	if !locked {
		state = "unlocked"
	}
	return writeResult(stdout, stderr, of, map[string]any{"app": name, "key": key, "locked": locked}, func() {
		_, _ = fmt.Fprintf(stdout, "secret %q on app %q %s\n", key, name, state)
	})
}

func printSecretKeysHuman(out io.Writer, keys []secretKeyResource) {
	if len(keys) == 0 {
		_, _ = fmt.Fprintln(out, "no secrets set")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "KEY\tLOCKED\tAGE\tSTALE\tBUILD")
	for _, k := range keys {
		_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\t%t\t%t\n", k.Key, k.Locked, formatSecretAge(k.UpdatedAt), k.Stale, k.BuildTime)
	}
	_ = tw.Flush()
}

// runAppsSecretsScan scans the app's env, or shows the scan recorded for one deployment.
func runAppsSecretsScan(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps secrets scan", "print the findings as JSON", stderr)
	var deployment string
	fs.StringVar(&deployment, "deployment", "", "show the secret scan recorded for this deployment id instead of scanning the env")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps secrets scan <name> [--deployment ID] [flags]\n\nScans an app's env for suspected credentials, or shows the scan\nrecorded for one deployment. Findings carry a fingerprint, never a value.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps secrets scan", "an app name", 1)
	if !ok {
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if deployment != "" {
		run, err := client.GetDeploymentSecretScan(ctx, name, deployment)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get secret scan for deployment %s of app %q: %w", deployment, name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, run, func() {
			_, _ = fmt.Fprintf(stdout, "deployment %s: %s (%s), %d files, %d findings\n", run.DeploymentID, run.Status, run.Action, run.FilesScanned, len(run.Findings))
			printSecretFindings(stdout, run.Findings)
		})
	}
	res, err := client.RunSecretScan(ctx, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("scan env of app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%d findings\n", len(res.Findings))
		printSecretFindings(stdout, res.Findings)
	})
}

func printSecretFindings(w io.Writer, findings []apiclient.SecretFinding) {
	for _, f := range findings {
		where := f.Var
		if where == "" {
			where = fmt.Sprintf("%s:%d", f.Path, f.Line)
		}
		_, _ = fmt.Fprintf(w, "  %s  %s  %s\n", f.RuleID, safeTerminalText(where), f.Fingerprint)
	}
}
