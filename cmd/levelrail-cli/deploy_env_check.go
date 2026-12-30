package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/envredact"
	"github.com/glincker/levelrail/internal/importplan"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
)

// envExampleMaxBytes bounds how much of an example file is read, it only holds names.
const envExampleMaxBytes = 1 << 20

// platformEnvKeys are set by the platform or the container runtime, never by the operator.
var platformEnvKeys = map[string]bool{"PORT": true, "HOST": true, "HOSTNAME": true, "PATH": true}

// deployEnv holds the variables "deploy" and "up" send. Its values are never printed.
type deployEnv struct {
	plain, secrets map[string]string
	file           string
	allowMissing   bool
	// badFlag names a flag given without KEY=VALUE; the text itself may be a secret, so it is dropped.
	badFlag string
	// target is what missing last checked, so fillMissing knows the folder and the app.
	target deployEnvTarget
}

// dotEnvName is the only file values are offered from, and only after a yes.
const dotEnvName = ".env"

func newDeployEnv() *deployEnv {
	// ref: 1a49f3164c4f
	return &deployEnv{plain: map[string]string{}, secrets: map[string]string{}}
}

func (d *deployEnv) bind(fs *flag.FlagSet) {
	pair := func(name string, dst map[string]string) func(string) error {
		return func(s string) error {
			k, v, ok := strings.Cut(s, "=")
			if !ok || k == "" {
				d.badFlag = name
				return nil
			}
			dst[k] = v
			return nil
		}
	}
	fs.Func("env", "runtime env var as KEY=VALUE, repeatable (stored on the app, visible in its env list)", pair("--env", d.plain))
	fs.Func("secret", "secret env var as KEY=VALUE, repeatable (stored encrypted, never shown again)", pair("--secret", d.secrets))
	fs.StringVar(&d.file, "env-file", "", "set the variables of a .env file; names that look sensitive are stored as secrets")
	fs.BoolVar(&d.allowMissing, "allow-missing-env", false, "deploy even when a variable the project needs has no value")
}

func (d *deployEnv) empty() bool {
	return len(d.plain) == 0 && len(d.secrets) == 0 && d.file == ""
}

func (d *deployEnv) has(key string) bool {
	_, p := d.plain[key]
	_, s := d.secrets[key]
	return p || s
}

func (d *deployEnv) validate() error {
	if d.badFlag != "" {
		return newValidationError("%s needs KEY=VALUE", d.badFlag)
	}
	for _, k := range slices.Sorted(maps.Keys(d.plain)) {
		if _, dup := d.secrets[k]; dup {
			return newValidationError("%s is given with both --env and --secret, pass it once", k)
		}
	}
	return nil
}

// deployEnvTarget is what is already known about the app the variables go to.
type deployEnvTarget struct {
	dir string
	svc *spec.Service
	app appResource
	// exists is false for an app this command is about to create.
	exists bool
	// provided are names this run sets another way, such as a database connection.
	provided []string
}

// addFile merges the --env-file entries. Flags win over the file, and a name keeps
// the storage it already has on the app so it never ends up both plain and secret.
func (d *deployEnv) addFile(ctx context.Context, client *Client, t deployEnvTarget, say func(string, ...any)) error {
	// Deferred so names from --env and --env-file are both covered.
	defer func() {
		for _, note := range loopbackNotes(d.plain, d.secrets) {
			say("warning: %s", note)
		}
	}()
	if d.file == "" {
		return nil
	}
	data, err := os.ReadFile(d.file)
	if err != nil {
		return newValidationError("read --env-file: %v", err)
	}
	entries, rep := scanEnvFile(data)
	if len(rep.Rejected) > 0 {
		lines := make([]string, 0, len(rep.Rejected))
		for _, r := range rep.Rejected {
			lines = append(lines, "  "+describeEnvIssue(r))
		}
		return newValidationError("--env-file %s has lines that cannot be used, nothing was changed:\n%s", d.file, strings.Join(lines, "\n"))
	}
	bound := map[string]bool{}
	for _, k := range t.provided {
		bound[k] = true
	}
	if t.exists {
		if list, lerr := client.ListBoundEnv(ctx, t.app.Name); lerr == nil {
			for _, b := range list {
				bound[b.Key] = true
			}
		}
	}
	last := map[string]string{}
	for _, e := range entries {
		last[e.Key] = e.Value
	}
	var plain, secret, skipped []string
	for _, k := range slices.Sorted(maps.Keys(last)) {
		v := last[k]
		switch {
		case d.has(k):
		case v == "" || v == apiclient.MaskedEnvValue || bound[k]:
			skipped = append(skipped, k)
		case t.storedAsSecret(k, v):
			d.secrets[k] = v
			secret = append(secret, k)
		default:
			d.plain[k] = v
			plain = append(plain, k)
		}
	}
	say("env file %s: %d plain (%s), %d secret (%s)", d.file, len(plain), nameList(plain), len(secret), nameList(secret))
	if len(skipped) > 0 {
		say("  skipped, empty, masked or set by a connection: %s", nameList(skipped))
	}
	return nil
}

func nameList(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

func (t deployEnvTarget) storedAsSecret(key, value string) bool {
	if slices.Contains(t.app.SecretEnv, key) {
		return true
	}
	if _, plain := t.app.Env[key]; plain {
		return false
	}
	if t.svc != nil {
		if v, ok := t.svc.Env[key]; ok {
			return v.Secret
		}
	}
	return envLooksSecret(key, value)
}

// envLooksSecret keeps browser-public names plain, since a build has to read them.
func envLooksSecret(key, value string) bool {
	if envredact.IsPublicName(key) {
		return false
	}
	sensitive, _ := envredact.Classify(key, value, nil)
	return sensitive || importplan.KeyLooksSecret(key)
}

// appSpecSource marks a variable the app spec requires, the only kind an existing app is stopped for.
const appSpecSource = "app spec"

// neededEnv is one variable the project says it needs.
type neededEnv struct {
	Key    string
	Secret bool
	Source string
}

// projectNeededEnv lists the required secrets of the app spec, then the names an
// example env file leaves blank or as a placeholder. Values are never returned.
func projectNeededEnv(dir string, svc *spec.Service) []neededEnv {
	var out []neededEnv
	seen := map[string]bool{}
	if svc != nil {
		for _, k := range slices.Sorted(maps.Keys(svc.Env)) {
			// The spec already decides every name it declares, so the example file does not.
			seen[k] = true
			if v := svc.Env[k]; v.Secret && v.Required {
				out = append(out, neededEnv{Key: k, Secret: true, Source: appSpecSource})
			}
		}
	}
	for _, name := range importplan.EnvExampleFiles {
		text, ok := readEnvExample(filepath.Join(dir, name))
		if !ok {
			continue
		}
		for _, e := range importplan.ParseEnvFile(text, name) {
			if seen[e.Key] || platformEnvKeys[e.Key] {
				continue
			}
			seen[e.Key] = true
			if e.Required {
				out = append(out, neededEnv{Key: e.Key, Secret: envLooksSecret(e.Key, ""), Source: name})
			}
		}
	}
	return out
}

func readEnvExample(path string) (string, bool) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	fh, err := os.Open(path) //nolint:gosec // the project directory the operator pointed at
	if err != nil {
		return "", false
	}
	defer func() { _ = fh.Close() }()
	b, err := io.ReadAll(io.LimitReader(fh, envExampleMaxBytes))
	return string(b), err == nil
}

// missing returns the needed variables that neither this command nor the app has.
func (d *deployEnv) missing(ctx context.Context, client *Client, t deployEnvTarget) []neededEnv {
	d.target = t
	var out []neededEnv
	for _, n := range projectNeededEnv(t.dir, t.svc) {
		if !d.has(n.Key) && !slices.Contains(t.provided, n.Key) {
			out = append(out, n)
		}
	}
	if len(out) == 0 || !t.exists {
		return out
	}
	out = dropKnown(out, appEnvNames(ctx, client, t.app, out))
	if len(out) == 0 {
		return nil
	}
	return dropKnown(out, inheritedEnvNames(ctx, client, t.app))
}

func dropKnown(in []neededEnv, known map[string]bool) []neededEnv {
	return slices.DeleteFunc(in, func(n neededEnv) bool { return known[n.Key] })
}

// appEnvNames asks the server which names the app has, since only it knows whether a
// declared secret holds a value. Without that answer the app's own lists decide.
func appEnvNames(ctx context.Context, client *Client, app appResource, needed []neededEnv) map[string]bool {
	known := map[string]bool{}
	keys := make([]apiclient.EnvWantedKey, 0, len(needed))
	for _, n := range needed {
		keys = append(keys, apiclient.EnvWantedKey{Key: n.Key})
	}
	res, err := client.CheckEnvContractKeys(ctx, app.Name, keys)
	if err != nil {
		for k := range app.Env {
			known[k] = true
		}
		for _, k := range app.SecretEnv {
			known[k] = true
		}
		return known
	}
	for _, n := range needed {
		known[n.Key] = true
	}
	for _, v := range res.Violations {
		if v.Kind == "missing" {
			delete(known, v.Key)
		}
	}
	return known
}

// inheritedEnvNames lists names the app gets from a connection, its environment, project
// or organization. A tier the token cannot read is left out.
func inheritedEnvNames(ctx context.Context, client *Client, app appResource) map[string]bool {
	known := map[string]bool{}
	if bound, err := client.ListBoundEnv(ctx, app.Name); err == nil {
		for _, b := range bound {
			known[b.Key] = true
		}
	}
	add := func(scope, id string) {
		if id == "" {
			return
		}
		if vars, err := client.ListSharedEnvAll(ctx, scope, id); err == nil {
			for _, v := range vars {
				known[v.Key] = true
			}
		}
	}
	add("environment", app.EnvironmentID)
	add("project", app.ProjectID)
	if app.ProjectID != "" {
		if p, err := client.GetProject(ctx, app.ProjectID); err == nil {
			add("organization", p.OrgID)
		}
	}
	return known
}

// fillMissing asks for each missing variable, or fails naming all of them when it cannot ask.
// An app that exists already runs without its example-file names, so those only warn.
func (d *deployEnv) fillMissing(app string, exists bool, missing []neededEnv, interactive bool, stdin io.Reader, stderr io.Writer, say func(string, ...any)) error {
	if d.allowMissing && len(missing) > 0 {
		say("deploying without a value for: %s", neededNames(missing))
		return nil
	}
	if exists {
		var required, example []neededEnv
		for _, n := range missing {
			if n.Source == appSpecSource {
				required = append(required, n)
			} else {
				example = append(example, n)
			}
		}
		if len(example) > 0 {
			// Not through say, which is silent with --json: a CI run has to see this.
			_, _ = fmt.Fprintf(stderr, "warning: app %q has no value for %s, listed in the example env file; deploying anyway\n", app, neededNames(example))
		}
		missing = required
	}
	switch {
	case len(missing) == 0:
		return nil
	case !interactive:
		return d.withDotEnvHint(missingEnvError(app, missing))
	}
	in := bufio.NewReader(stdin)
	if missing = d.offerDotEnv(app, missing, in, stderr); len(missing) == 0 {
		return nil
	}
	_, _ = fmt.Fprintf(stderr, "%q needs %d variable(s) that have no value yet. Press Enter to leave one unset.\n", app, len(missing))
	var unset []neededEnv
	for _, n := range missing {
		value, err := askEnvValue(n, in, stderr)
		if err != nil {
			return err
		}
		if value == "" {
			unset = append(unset, n)
			continue
		}
		dst := d.plain
		if n.Secret || envLooksSecret(n.Key, value) {
			dst = d.secrets
		}
		dst[n.Key] = value
	}
	if len(unset) > 0 {
		say("left unset: %s", neededNames(unset))
	}
	return nil
}

// dotEnvPath is the project's .env, or "" when there is none or --env-file already names one.
func (d *deployEnv) dotEnvPath() string {
	if d.file != "" || d.target.dir == "" {
		return ""
	}
	p := filepath.Join(d.target.dir, dotEnvName)
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return p
}

// withDotEnvHint names the file for a run that cannot ask, without opening it.
func (d *deployEnv) withDotEnvHint(err error) error {
	p := d.dotEnvPath()
	if p == "" {
		return err
	}
	return fmt.Errorf("%w\n%s was not read; to send it, every name in it, add --env-file %s", err, p, shellQuote(p))
}

// offerDotEnv asks once, by name, to take missing values from the project's .env.
// Only needed names are sent; it returns those still without a value.
func (d *deployEnv) offerDotEnv(app string, missing []neededEnv, in *bufio.Reader, stderr io.Writer) []neededEnv {
	path, values, found, rest := d.fromDotEnv(missing)
	if len(found) == 0 {
		return missing
	}
	secret := map[string]bool{}
	names := make([]string, 0, len(found))
	for _, n := range found {
		secret[n.Key] = n.Secret || d.target.storedAsSecret(n.Key, values[n.Key])
		kind := "plain"
		if secret[n.Key] {
			kind = "secret"
		}
		names = append(names, n.Key+" ("+kind+")")
	}
	if !confirmDotEnv(path, app, names, in, stderr) {
		return missing
	}
	for _, n := range found {
		dst := d.plain
		if secret[n.Key] {
			dst = d.secrets
		}
		dst[n.Key] = values[n.Key]
	}
	return rest
}

// fromDotEnv splits missing into the names the project's .env has a value for and the rest.
func (d *deployEnv) fromDotEnv(missing []neededEnv) (path string, values map[string]string, found, rest []neededEnv) {
	if path = d.dotEnvPath(); path == "" {
		return "", nil, nil, missing
	}
	text, ok := readEnvExample(path)
	if !ok {
		return path, nil, nil, missing
	}
	entries, _ := scanEnvFile([]byte(text))
	values = map[string]string{}
	for _, e := range entries {
		values[e.Key] = e.Value
	}
	for _, n := range missing {
		if v := values[n.Key]; v != "" && v != apiclient.MaskedEnvValue {
			found = append(found, n)
		} else {
			rest = append(rest, n)
		}
	}
	return path, values, found, rest
}

// confirmDotEnv asks before anything from the file leaves the machine; the default is no.
func confirmDotEnv(path, app string, names []string, in *bufio.Reader, stderr io.Writer) bool {
	return askYes(in, stderr, fmt.Sprintf("%s has a value for %s. Send these to %q? Nothing else in the file is sent.", path, strings.Join(names, ", "), app))
}

func askEnvValue(n neededEnv, in *bufio.Reader, stderr io.Writer) (string, error) {
	if n.Secret {
		v, err := promptHidden(stderr, fmt.Sprintf("  %s (secret, from %s, input hidden): ", n.Key, n.Source))
		if err != nil {
			return "", fmt.Errorf("read a value for %s, nothing was changed: %w", n.Key, err)
		}
		return strings.TrimSpace(v), nil
	}
	_, _ = fmt.Fprintf(stderr, "  %s (from %s): ", n.Key, n.Source)
	line, err := typedLine(in)
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", newValidationError("input ended before a value for %s, nothing was changed", n.Key)
	}
	return strings.TrimSpace(line), nil
}

func neededNames(in []neededEnv) string {
	names := make([]string, 0, len(in))
	for _, n := range in {
		names = append(names, n.Key)
	}
	return strings.Join(names, ", ")
}

func missingEnvError(app string, missing []neededEnv) error {
	var b strings.Builder
	for _, n := range missing {
		how := "--env"
		if n.Secret {
			how = "--secret"
		}
		fmt.Fprintf(&b, "  %s %s=VALUE (%s)\n", how, n.Key, n.Source)
	}
	return newValidationError("app %q needs %d variable(s) that have no value, nothing was changed:\n%spass them with --env-file PATH, which keeps values off the command line, or as shown, or add --allow-missing-env to deploy without them", app, len(missing), b.String())
}

// check refuses names or values the server would reject, before anything is created.
func (d *deployEnv) check() error {
	if err := apiclient.PrecheckEnv(d.plain, false); err != nil {
		return newValidationError("%v", err)
	}
	if err := apiclient.PrecheckEnv(d.secrets, true); err != nil {
		return newValidationError("%v", err)
	}
	return nil
}

// canAskEnv reports whether a missing value may be asked for on this run.
func canAskEnv(stdin io.Reader, yes, jsonOut bool) bool {
	return !yes && !jsonOut && !ciMode && isTerminal(stdin)
}

// asArgs repeats the flags for the upload deploy that "up" falls back to.
func (d *deployEnv) asArgs() []string {
	var args []string
	for _, k := range slices.Sorted(maps.Keys(d.plain)) {
		args = append(args, "--env", k+"="+d.plain[k])
	}
	for _, k := range slices.Sorted(maps.Keys(d.secrets)) {
		args = append(args, "--secret", k+"="+d.secrets[k])
	}
	if d.file != "" {
		args = append(args, "--env-file", d.file)
	}
	if d.allowMissing {
		args = append(args, "--allow-missing-env")
	}
	return args
}

// dropEnvFile keeps the --env-file out of the upload, or its secrets would be stored
// again as source and could end up in the image. An exact --include still wins.
func (d *deployEnv) dropEnvFile(plan *sourceupload.Plan, include []string) {
	if d.file == "" {
		return
	}
	envInfo, err := os.Stat(d.file)
	if err != nil {
		return
	}
	plan.Files = slices.DeleteFunc(plan.Files, func(f sourceupload.File) bool {
		if slices.ContainsFunc(include, func(p string) bool { return filepath.ToSlash(filepath.Clean(p)) == f.Path }) {
			return false
		}
		st, serr := os.Stat(filepath.Join(plan.Root, filepath.FromSlash(f.Path)))
		if serr != nil || !os.SameFile(envInfo, st) {
			return false
		}
		plan.Total -= f.Size
		return true
	})
}

func mergedEnv(base, add map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(add))
	maps.Copy(out, base)
	maps.Copy(out, add)
	return out
}

func setAppSecrets(ctx context.Context, client *Client, app string, secrets map[string]string, say func(string, ...any)) error {
	for _, key := range slices.Sorted(maps.Keys(secrets)) {
		if err := client.SetSecret(ctx, app, key, secrets[key], false); err != nil {
			return fmt.Errorf("set secret %s on app %q, no build was started: %w", key, app, err)
		}
		say("set secret %s on %q", key, app)
	}
	return nil
}
