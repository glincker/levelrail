package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsHelpersUsage(prog string) string {
	// ref: ea513f542e80
	return fmt.Sprintf(`Usage:
  %[1]s apps helpers <app-name> [flags]
  %[1]s apps helpers <app-name> --add init|sidecar --name NAME [--image IMG] [--arg A]... [--env K=V]... [--timeout 5m] [--first]
  %[1]s apps helpers <app-name> --remove init|sidecar --name NAME

List, add or remove the init steps and sidecars of an app. --add with an
existing name replaces that helper. A running app restarts to apply it.
Env values are never printed back.

Flags:
  --add string            add a helper of this kind: init or sidecar
  --remove string         remove a helper of this kind: init or sidecar
  --name string           helper name
  --image string          image (an init step without one runs the app's image)
  --arg string            one command argument, repeatable
  --env string            KEY=VALUE, repeatable
  --timeout string        init step time limit, a duration
  --first                 put the helper first instead of last
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

type helperEdit struct {
	kind, name, image, timeout string
	args, env                  []string
	remove, first              bool
}

// runAppsHelpers implements "apps helpers".
func runAppsHelpers(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps helpers"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var add, remove, helperName, image, timeout string
	var first bool
	var cmdArgs, env repeatedFlag
	fs.StringVar(&add, "add", "", "add a helper of this kind: init or sidecar")
	fs.StringVar(&remove, "remove", "", "remove a helper of this kind: init or sidecar")
	fs.StringVar(&helperName, "name", "", "helper name")
	fs.StringVar(&image, "image", "", "image")
	fs.StringVar(&timeout, "timeout", "", "init step time limit")
	fs.BoolVar(&first, "first", false, "put the helper first")
	fs.Var(&cmdArgs, "arg", "one command argument, repeatable")
	fs.Var(&env, "env", "KEY=VALUE, repeatable")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsHelpersUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	if add != "" && remove != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: use --add or --remove, not both", label))
	}
	edit := helperEdit{kind: add + remove, name: helperName, image: image, timeout: timeout, args: cmdArgs, env: env, remove: remove != "", first: first}
	if edit.kind != "" && ((edit.kind != "init" && edit.kind != "sidecar") || edit.name == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: give init or sidecar and --name", label))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	cfg, err := client.GetAppHelpers(ctx, name)
	if err != nil {
		return fail(err)
	}
	if edit.kind != "" {
		next, err := editHelpers(cfg, edit)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s: %s", label, err))
		}
		if cfg, err = client.SetAppHelpers(ctx, name, next); err != nil {
			return fail(err)
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, cfg, func() {
		if len(cfg.Init)+len(cfg.Sidecars) == 0 {
			_, _ = fmt.Fprintf(stdout, "app %q has no init steps or sidecars\n", name)
			return
		}
		printList := func(kind string, list []apiclient.AppHelperSpec) {
			for _, h := range list {
				_, _ = fmt.Fprintf(stdout, "  %-7s  %s  %s  %s\n", kind, h.Name, h.Image, strings.Join(h.Command, " "))
			}
		}
		printList("init", cfg.Init)
		printList("sidecar", cfg.Sidecars)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// editHelpers returns cfg with one helper added, replaced or removed. Stored
// env values of every other helper are kept by key.
func editHelpers(cfg apiclient.AppHelpersConfig, e helperEdit) (apiclient.AppHelpersConfig, error) {
	for _, list := range [][]apiclient.AppHelperSpec{cfg.Init, cfg.Sidecars} {
		for i := range list {
			list[i].KeepEnv, list[i].EnvKeys = list[i].EnvKeys, nil
		}
	}
	list := &cfg.Sidecars
	if e.kind == "init" {
		list = &cfg.Init
	}
	at := slices.IndexFunc(*list, func(h apiclient.AppHelperSpec) bool { return h.Name == e.name })
	if e.remove {
		if at < 0 {
			return cfg, fmt.Errorf("no %s named %q", e.kind, e.name)
		}
		*list = slices.Delete(*list, at, at+1)
		return cfg, nil
	}
	h := apiclient.AppHelperSpec{Name: e.name, Image: e.image, Command: e.args, Timeout: e.timeout, Env: map[string]string{}}
	for _, pair := range e.env {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || k == "" {
			return cfg, fmt.Errorf("--env takes KEY=VALUE, got %q", k)
		}
		h.Env[k] = v
	}
	if at >= 0 {
		for _, k := range (*list)[at].KeepEnv {
			if _, set := h.Env[k]; !set {
				h.KeepEnv = append(h.KeepEnv, k)
			}
		}
		*list = slices.Delete(*list, at, at+1)
	}
	switch {
	case e.first:
		*list = slices.Insert(*list, 0, h)
	case at >= 0:
		*list = slices.Insert(*list, at, h)
	default:
		*list = append(*list, h)
	}
	return cfg, nil
}
