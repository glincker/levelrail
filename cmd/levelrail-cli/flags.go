package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
)

// Flag values are read live by the app. Every verb but create and evaluate takes <app> first.
func runFlags(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, flagsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, flagsUsage(prog))
		return exitOK
	case "create":
		return runFlagsCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runFlagsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runFlagsGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runFlagsSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runFlagsDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "evaluate":
		return runFlagsEvaluate(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown flags subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, flagsUsage(prog))
		return exitUsage
	}
}

func flagsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s flags create <app> --key KEY --name NAME [--description DESC] [--disabled] [--rollout PERCENT]
      [--env NAME=on|off] [--rule RULE] [flags]
  %[1]s flags list [app] [flags]
  %[1]s flags get <app> <id> [flags]
  %[1]s flags set <app> <id> --name NAME [--description DESC] [--disabled] [--rollout PERCENT] [flags]
  %[1]s flags set <app> <id> [--env NAME=on|off|inherit] [--rule RULE] [--clear-rules] [flags]
  %[1]s flags delete <app> <id> [flags]
  %[1]s flags evaluate [key] [--targeting-key ID] [--environment NAME] [--attr NAME=VALUE] [flags]

Manage feature flags: a boolean (plus an optional gradual rollout
percentage) an app's own running code reads live via GET
/api/v1/flags/evaluate/{key}, using a read-scoped API token injected as a
secret env var. Changes take effect immediately, no redeploy or restart
needed, since a flag's value is never baked into a container. Key is
globally unique across the whole control plane and cannot be changed
after create. AbilityWrite-gated on create/set/delete, AbilityRead on
list/get.

Run "%[1]s flags <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func featureFlagFlags(fs *flag.FlagSet, name, description *string, disabled *bool, rollout *int) {
	fs.StringVar(name, "name", "", "human-readable name (required)")
	fs.StringVar(description, "description", "", "optional description")
	fs.BoolVar(disabled, "disabled", false, "create/save the flag disabled (default: enabled)")
	fs.IntVar(rollout, "rollout", 100, "rollout percentage, 0-100 (default: 100, fully on when enabled)")
}

// featureFlagTargetingFlags holds the repeatable --env and --rule options.
type featureFlagTargetingFlags struct {
	envs  repeatedFlag
	rules repeatedFlag
}

func (t *featureFlagTargetingFlags) register(fs *flag.FlagSet) {
	fs.Var(&t.envs, "env", "environment value as NAME=on or NAME=off (repeatable)")
	fs.Var(&t.rules, "rule", "attribute rule as \"plan=pro\" or \"country in DE,AT\" (repeatable)")
}

// applyFeatureFlagEnvs merges --env values into current; "inherit" removes one.
func applyFeatureFlagEnvs(current map[string]bool, values []string) (map[string]bool, error) {
	out := map[string]bool{}
	maps.Copy(out, current)
	for _, v := range values {
		name, state, ok := strings.Cut(v, "=")
		switch {
		case ok && name != "" && state == "on":
			out[name] = true
		case ok && name != "" && state == "off":
			out[name] = false
		case ok && name != "" && state == "inherit":
			delete(out, name)
		default:
			return nil, fmt.Errorf("--env %q must be NAME=on, NAME=off or NAME=inherit", v)
		}
	}
	return out, nil
}

func parseFeatureFlagRules(values []string) ([]featureFlagRule, error) {
	out := make([]featureFlagRule, 0, len(values))
	for _, v := range values {
		// "=" is checked first unless " in " comes before it, so either can appear in a value.
		eq, in := strings.Index(v, "="), strings.Index(v, " in ")
		var rule featureFlagRule
		switch {
		case in > 0 && (eq < 0 || in < eq):
			rule = featureFlagRule{Attribute: strings.TrimSpace(v[:in]), Operator: "in"}
			for _, item := range strings.Split(v[in+len(" in "):], ",") {
				if item = strings.TrimSpace(item); item != "" {
					rule.Values = append(rule.Values, item)
				}
			}
		case eq > 0:
			rule = featureFlagRule{Attribute: strings.TrimSpace(v[:eq]), Operator: "equals", Values: []string{strings.TrimSpace(v[eq+1:])}}
		default:
			return nil, fmt.Errorf("--rule %q must look like \"plan=pro\" or \"country in DE,AT\"", v)
		}
		out = append(out, rule)
	}
	return out, nil
}

func runFlagsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "flags create", "print the created flag as JSON to stdout and nothing else", stderr)
	var key, name, description string
	var disabled bool
	var rollout int
	fs.StringVar(&key, "key", "", "the string an app looks up this flag by, globally unique (required)")
	featureFlagFlags(fs, &name, &description, &disabled, &rollout)
	var targeting featureFlagTargetingFlags
	targeting.register(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, flagsCreateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	appName, ok := requireOneArg(fs, stderr, prog, "flags create", "app name")
	if !ok {
		return exitUsage
	}
	if key == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--key is required"))
	}
	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}

	req := featureFlagRequest{
		Key: key, Name: name, Description: description, Enabled: !disabled, RolloutPercentage: rollout,
	}
	if len(targeting.envs) > 0 {
		envs, err := applyFeatureFlagEnvs(nil, targeting.envs)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
		}
		req.Environments = &envs
	}
	if len(targeting.rules) > 0 {
		rules, err := parseFeatureFlagRules(targeting.rules)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
		}
		req.Rules = &rules
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	created, err := client.CreateFeatureFlag(context.Background(), appName, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create feature flag for app %q: %w", appName, err))
	}

	return writeFeatureFlagResult(stdout, stderr, of, created, func() {
		_, _ = fmt.Fprintf(stdout, "feature flag %q (%s) created for app %q\n", created.Key, created.ID, appName)
	})
}

func flagsCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s flags create <app> --key KEY --name NAME [--description DESC] [--disabled] [--rollout PERCENT] [flags]

Creates a new feature flag owned by <app>. --key must be globally unique
across the whole control plane: it's the same string the evaluate route
(GET /api/v1/flags/evaluate/{key}) looks up by, and it cannot be changed
after create.

Flags:
  --key string            globally unique lookup key (required)
  --name string           human-readable name (required)
  --description string    optional description
  --disabled                 create the flag disabled (default: enabled)
  --rollout int              rollout percentage, 0-100 (default: 100)
  --env NAME=on|off       value for one environment, replaces enabled there (repeatable)
  --rule RULE             "plan=pro" or "country in DE,AT", on when any rule matches (repeatable)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the created flag as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runFlagsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "flags list", "print flags as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, flagsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if fs.NArg() == 0 {
		return runFlagsListAll(client, stdout, stderr, jsonOut, of)
	}
	appName, ok := requireOneArg(fs, stderr, prog, "flags list", "app name")
	if !ok {
		return exitUsage
	}

	flags, err := client.ListFeatureFlags(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list feature flags for app %q: %w", appName, err))
	}

	return writeFeatureFlagResult(stdout, stderr, of, flags, func() { printFeatureFlagsTable(stdout, flags) })
}

func printFeatureFlagsTable(out io.Writer, flags []featureFlagResource) {
	if len(flags) == 0 {
		_, _ = fmt.Fprintln(out, "no feature flags")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tKEY\tNAME\tENABLED\tROLLOUT\tENVIRONMENTS")
	for _, f := range flags {
		envs := []string{}
		for _, env := range slices.Sorted(maps.Keys(f.Environments)) {
			envs = append(envs, sanitizeServerText(env)+"="+featureFlagState(f.Environments[env]))
		}
		if len(envs) == 0 {
			envs = []string{"-"}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%d%%\t%s\n", sanitizeServerText(f.ID), sanitizeServerText(f.Key), sanitizeServerText(f.Name), f.Enabled, f.RolloutPercentage, strings.Join(envs, ","))
	}
	_ = tw.Flush()
}

func flagsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s flags list [app] [flags]

Lists the feature flags owned by <app>.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print flags as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func featureFlagState(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// printFeatureFlagStillOn warns that a switched off flag is still on somewhere.
func printFeatureFlagStillOn(out io.Writer, f featureFlagResource) {
	if f.Enabled {
		return
	}
	var on []string
	for _, env := range slices.Sorted(maps.Keys(f.Environments)) {
		if f.Environments[env] {
			on = append(on, sanitizeServerText(env))
		}
	}
	if len(on) > 0 {
		_, _ = fmt.Fprintf(out, "Still on in: %s\n", strings.Join(on, ", "))
	}
}

// appAndFlagIDLabel is requireArgs' argsLabel for "flags get/set/delete
// <app> <id>", the same "an app name and a resource id" shape
// appAndTaskIDLabel establishes for scheduled tasks.
const appAndFlagIDLabel = "an app name and a flag id"

func parseAppAndFlagID(fs *flag.FlagSet, args []string, stderr io.Writer, prog, cmdLabel string) (appName, id string, exitCode int, ok bool) {
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return "", "", exitOK, false
		}
		return "", "", exitUsage, false
	}
	rest, argsOK := requireArgs(fs, stderr, prog, cmdLabel, appAndFlagIDLabel, 2)
	if !argsOK {
		return "", "", exitUsage, false
	}
	return rest[0], rest[1], exitOK, true
}

func runFlagsGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "flags get", "print the flag as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, flagsGetUsage(prog)) }

	appName, id, code, ok := parseAppAndFlagID(fs, args, stderr, prog, "flags get")
	if !ok {
		return code
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	f, err := client.GetFeatureFlag(context.Background(), appName, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get feature flag %q: %w", id, err))
	}

	return writeFeatureFlagResult(stdout, stderr, of, f, func() { printFeatureFlagHuman(stdout, f) })
}

func printFeatureFlagHuman(out io.Writer, f featureFlagResource) {
	_, _ = fmt.Fprintf(out, "id:          %s\n", sanitizeServerText(f.ID))
	_, _ = fmt.Fprintf(out, "key:         %s\n", sanitizeServerText(f.Key))
	_, _ = fmt.Fprintf(out, "app:         %s\n", sanitizeServerText(f.ServiceName))
	_, _ = fmt.Fprintf(out, "name:        %s\n", sanitizeServerText(f.Name))
	if f.Description != "" {
		_, _ = fmt.Fprintf(out, "description: %s\n", sanitizeServerText(f.Description))
	}
	_, _ = fmt.Fprintf(out, "enabled:     %t\n", f.Enabled)
	_, _ = fmt.Fprintf(out, "rollout:     %d%%\n", f.RolloutPercentage)
	for _, env := range slices.Sorted(maps.Keys(f.Environments)) {
		_, _ = fmt.Fprintf(out, "env:         %s=%s\n", sanitizeServerText(env), featureFlagState(f.Environments[env]))
	}
	for _, r := range f.Rules {
		sep := "="
		if r.Operator == "in" {
			sep = " in "
		}
		_, _ = fmt.Fprintf(out, "rule:        %s%s%s\n", sanitizeServerText(r.Attribute), sep, sanitizeServerText(strings.Join(r.Values, ",")))
	}
}

func flagsGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s flags get <app> <id> [flags]

Shows one feature flag's full metadata.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the flag as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runFlagsSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "flags set", "print the updated flag as JSON to stdout and nothing else", stderr)
	var name, description string
	var disabled bool
	var rollout int
	featureFlagFlags(fs, &name, &description, &disabled, &rollout)
	var targeting featureFlagTargetingFlags
	var clearRules bool
	targeting.register(fs)
	fs.BoolVar(&clearRules, "clear-rules", false, "remove every attribute rule")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, flagsSetUsage(prog)) }

	appName, id, code, ok := parseAppAndFlagID(fs, args, stderr, prog, "flags set")
	if !ok {
		return code
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	targeted := len(targeting.envs) > 0 || len(targeting.rules) > 0 || clearRules
	if name == "" && !targeted {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if clearRules && len(targeting.rules) > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("use either --rule or --clear-rules"))
	}
	if _, err := applyFeatureFlagEnvs(nil, targeting.envs); err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	rules, err := parseFeatureFlagRules(targeting.rules)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	req := featureFlagRequest{Name: name, Description: description, Enabled: !disabled, RolloutPercentage: rollout}
	if targeted {
		// A targeting change keeps every setting the caller did not name.
		current, err := client.GetFeatureFlag(context.Background(), appName, id)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get feature flag %q: %w", id, err))
		}
		given := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
		if !given["name"] {
			req.Name = current.Name
		}
		if !given["description"] {
			req.Description = current.Description
		}
		if !given["disabled"] {
			req.Enabled = current.Enabled
		}
		if !given["rollout"] {
			req.RolloutPercentage = current.RolloutPercentage
		}
		if len(targeting.envs) > 0 {
			envs, err := applyFeatureFlagEnvs(current.Environments, targeting.envs)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
			}
			req.Environments = &envs
		}
		if len(targeting.rules) > 0 || clearRules {
			req.Rules = &rules
		}
	}
	updated, err := client.UpdateFeatureFlag(context.Background(), appName, id, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set feature flag %q: %w", id, err))
	}

	return writeFeatureFlagResult(stdout, stderr, of, updated, func() {
		_, _ = fmt.Fprintf(stdout, "feature flag %q updated (enabled=%t, rollout=%d%%), takes effect immediately\n", sanitizeServerText(updated.Key), updated.Enabled, updated.RolloutPercentage)
		printFeatureFlagStillOn(stdout, updated)
	})
}

func flagsSetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s flags set <app> <id> --name NAME [--description DESC] [--disabled] [--rollout PERCENT] [flags]

Replaces name, description, enabled and rollout: --name must be supplied,
and an option left out returns to its default. Environment values and rules
are kept unless named. With --env, --rule or --clear-rules, every other
option left out keeps its saved value too. Key cannot be changed. Takes effect
immediately for every caller of GET /api/v1/flags/evaluate/{key}, no
redeploy or restart needed.

Flags:
  --name string           human-readable name (required)
  --description string    optional description
  --disabled                 save the flag disabled (default: enabled)
  --rollout int              rollout percentage, 0-100 (default: 100)
  --env NAME=on|off|inherit  set or remove one environment value, others are kept (repeatable)
  --rule RULE             replace all rules with the given ones (repeatable)
  --clear-rules              remove every rule
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the updated flag as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runFlagsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "flags delete", "print {} to stdout on success instead of a plain confirmation", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, flagsDeleteUsage(prog)) }

	appName, id, code, ok := parseAppAndFlagID(fs, args, stderr, prog, "flags delete")
	if !ok {
		return code
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut := *tokenFlagP, *apiURLFlagP, *profileFlagP, *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.DeleteFeatureFlag(context.Background(), appName, id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete feature flag %q: %w", id, err))
	}

	return writeFeatureFlagResult(stdout, stderr, of, map[string]any{}, func() {
		_, _ = fmt.Fprintf(stdout, "feature flag %q deleted\n", id)
	})
}

func flagsDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s flags delete <app> <id> [flags]

Deletes a feature flag. Any app still calling GET
/api/v1/flags/evaluate/{key} for it afterward gets a 404.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {} to stdout on success instead of a plain confirmation
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// Same success output shape as writeScheduledTaskResult.
func writeFeatureFlagResult(stdout, stderr io.Writer, of outputFlags, value any, plainOut func()) int {
	return writeResult(stdout, stderr, of, value, func() { plainOut() })
}

// runFlagsEvaluate asks the OpenFeature endpoints what an SDK would be told.
func runFlagsEvaluate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var targetingKey, environment string
	var attrs repeatedFlag
	c, code, ok := parseCLICall(prog, "flags evaluate", flagsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&targetingKey, "targeting-key", "", "who is asking, decides the rollout bucket")
		fs.StringVar(&environment, "environment", "", "environment to evaluate in")
		fs.Var(&attrs, "attr", "attribute as NAME=VALUE (repeatable)")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) > 1 {
		return c.invalid("flags evaluate takes at most one key")
	}
	evalContext := map[string]string{}
	for _, a := range attrs {
		name, value, found := strings.Cut(a, "=")
		if !found || name == "" {
			return c.invalid("--attr %q must be NAME=VALUE", a)
		}
		evalContext[name] = value
	}
	if targetingKey != "" {
		evalContext["targetingKey"] = targetingKey
	}
	if environment != "" {
		evalContext["environment"] = environment
	}
	printOne := func(key, reason string, on bool) {
		_, _ = fmt.Fprintf(stdout, "%s  %s  (%s)\n", sanitizeServerText(key), featureFlagState(on), sanitizeServerText(reason))
	}
	if len(c.fs.Args()) == 1 {
		key := c.fs.Args()[0]
		res, err := c.client.EvaluateFlag(context.Background(), key, evalContext)
		if err != nil {
			return c.fail(fmt.Errorf("evaluate flag %q: %w", key, err))
		}
		return c.render(res, func() { printOne(res.Key, res.Reason, res.Value) })
	}
	res, err := c.client.EvaluateFlags(context.Background(), evalContext)
	if err != nil {
		return c.fail(fmt.Errorf("evaluate flags: %w", err))
	}
	return c.render(res, func() {
		for _, f := range res.Flags {
			printOne(f.Key, f.Reason, f.Value)
		}
	})
}
