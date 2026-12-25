package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runPluginsConfig(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c0d49be18195
	if len(args) > 0 {
		switch args[0] {
		case "get":
			return runPluginsConfigGet(prog, args[1:], stdout, stderr, lookupEnv)
		case "set":
			return runPluginsConfigSet(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprint(stderr, pluginsUsage(prog))
	return exitUsage
}

func runPluginsConfigGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins config get", "print the settings as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "plugins config get", "plugin name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	cfg, err := client.GetPluginConfig(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plugins config get %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, cfg, func() { printPluginConfig(stdout, prog, cfg) })
}

func printPluginConfig(out io.Writer, prog string, cfg apiclient.PluginConfig) {
	line := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	keys := make([]string, 0, len(cfg.Config))
	for k := range cfg.Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if isHiddenValue(cfg.Config[k]) {
			line("%s = (set, not shown)", k)
			continue
		}
		line("%s = %s", k, cfg.Config[k])
	}
	if cfg.ValuesHidden {
		line("values are hidden because the plugin has not said which fields are secret")
	}
	if len(keys) == 0 {
		line("no settings saved")
	}
	for _, f := range cfg.Schema {
		required := ""
		if f.Required {
			required = ", required"
		}
		line("field %s (%s%s) %s", f.Name, f.Type, required, strings.TrimSpace(strconv.Quote(f.Description)))
	}
	if !cfg.SchemaAvailable {
		line("the plugin is stopped or publishes no schema, so fields cannot be listed")
	}
	if len(cfg.NeedsSettings) > 0 {
		line("needs settings: %s\nnext: %s plugins config set %s %s=VALUE", strings.Join(cfg.NeedsSettings, ", "), prog, cfg.Plugin, cfg.NeedsSettings[0])
	}
}

func runPluginsConfigSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "plugins config set", "print the result as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pluginsUsage(prog)) }
	file := fs.String("file", "", "JSON object that replaces the settings")
	confirmHosts := fs.String("confirm-hosts", "", "comma separated new outbound hosts you accept")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) == 0 || (len(rest) == 1 && *file == "") {
		_, _ = fmt.Fprintf(stderr, "%s: plugins config set needs a plugin name and --file or key=value pairs\n", prog)
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plugins config set %q: %w", name, err))
	}
	current, err := client.GetPluginConfig(ctx, name)
	if err != nil {
		return fail(err)
	}
	next, err := buildPluginConfig(current, *file, rest[1:])
	if err != nil {
		return fail(err)
	}
	printPluginConfigPlan(stderr, current, next)
	up := apiclient.PluginConfigUpdate{Config: next, Revision: current.Revision}
	for _, h := range strings.Split(*confirmHosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			up.ConfirmHosts = append(up.ConfirmHosts, h)
		}
	}
	res, err := client.SetPluginConfig(ctx, name, up)
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		switch {
		case len(res.Changed) == 0 && len(res.AddedHosts) == 0 && len(res.RemovedHosts) == 0:
			_, _ = fmt.Fprintf(stdout, "nothing to change for %q\n", name)
		case res.Restarted:
			_, _ = fmt.Fprintf(stdout, "settings of %q saved and the plugin restarted\n", name)
		default:
			_, _ = fmt.Fprintf(stdout, "settings of %q saved, they apply when it is enabled\n", name)
		}
	})
}

// buildPluginConfig starts from the file or the current settings and applies key=value pairs.
// An empty value removes a setting, except a hidden one, which the server keeps.
func buildPluginConfig(current apiclient.PluginConfig, file string, pairs []string) (map[string]json.RawMessage, error) {
	next := map[string]json.RawMessage{}
	if file != "" {
		b, err := os.ReadFile(file) //nolint:gosec // the path is the operator's own argument
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &next); err != nil || next == nil {
			return nil, errors.New("the file must hold a JSON object")
		}
	} else {
		for k, v := range current.Config {
			next[k] = v
		}
	}
	types := map[string]string{}
	for _, f := range current.Schema {
		types[f.Name] = f.Type
	}
	for _, pair := range pairs {
		key, value, found := strings.Cut(pair, "=")
		if !found || key == "" {
			return nil, errors.New("settings are given as key=value")
		}
		if value == "" {
			delete(next, key)
			continue
		}
		raw, err := pluginConfigValue(types[key], value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		next[key] = raw
	}
	return next, nil
}

func pluginConfigValue(kind, value string) (json.RawMessage, error) {
	switch kind {
	case "boolean":
		b, err := strconv.ParseBool(value)
		if err != nil {
			return nil, errors.New("must be true or false")
		}
		return json.Marshal(b)
	case "number", "integer", "json":
		if !json.Valid([]byte(value)) {
			return nil, fmt.Errorf("must be valid %s", kind)
		}
		return json.RawMessage(value), nil
	default:
		return json.Marshal(value)
	}
}

// printPluginConfigPlan shows the values about to be replaced or removed.
func printPluginConfigPlan(out io.Writer, current apiclient.PluginConfig, next map[string]json.RawMessage) {
	keys := make([]string, 0, len(current.Config))
	for k := range current.Config {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v, kept := next[k]
		switch {
		case !kept && !isHiddenValue(current.Config[k]):
			_, _ = fmt.Fprintf(out, "removing %s (was %s)\n", k, current.Config[k])
		case !kept:
			_, _ = fmt.Fprintf(out, "leaving %s out (a hidden secret is kept, send null to remove it)\n", k)
		case sameJSON(v, current.Config[k]):
		case isHiddenValue(current.Config[k]):
			_, _ = fmt.Fprintf(out, "replacing %s (old value is not shown)\n", k)
		default:
			_, _ = fmt.Fprintf(out, "replacing %s (was %s)\n", k, current.Config[k])
		}
	}
}

func isHiddenValue(v json.RawMessage) bool {
	var s string
	return json.Unmarshal(v, &s) == nil && s == apiclient.PluginSecretMarker
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xs, _ := json.Marshal(x)
	ys, _ := json.Marshal(y)
	return string(xs) == string(ys)
}
