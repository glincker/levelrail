package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsEnvContractUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps env contract show <name> [flags]                  print the declared required keys
  %[1]s apps env contract set <name> [--rule '[?]KEY[=FORMAT]']... [--secret KEY]... [--file contract.json] [--add] [flags]
  %[1]s apps env contract check <name> [flags]                 exit 1 when a required key is missing, empty or malformed

A rule is KEY, or KEY=FORMAT with FORMAT one of nonempty, url, port, int, bool or
enum:a,b. A leading ? makes the key optional (checked only when set). set replaces the
whole contract unless --add is given. Names and reasons are printed, never values.
`, prog)
}

func runAppsEnvContract(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsEnvContractUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsEnvContractUsage(prog))
		return exitOK
	case "show":
		return runEnvContractShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runEnvContractSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "check":
		return runEnvContractCheck(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps env contract subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsEnvContractUsage(prog))
		return exitUsage
	}
}

func runEnvContractShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env contract show", "print the contract as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: apps env contract show takes exactly one app name\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetEnvContract(context.Background(), fs.Arg(0))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printEnvContract(stdout, res) })
}

func printEnvContract(out io.Writer, res apiclient.EnvContractResource) {
	_, _ = fmt.Fprintf(out, "deploy mode: %s\n", res.Mode)
	if len(res.Rules) == 0 {
		_, _ = fmt.Fprintln(out, "no required keys declared")
		return
	}
	for _, r := range res.Rules {
		req := "required"
		if !r.Required {
			req = "optional"
		}
		secret := ""
		if r.Secret {
			secret = " secret"
		}
		_, _ = fmt.Fprintf(out, "%-8s %-28s %-12s%s  (%s)\n", req, r.Key, r.Format, secret, r.Source)
	}
}

func parseContractRule(s string) (apiclient.EnvContractRule, error) {
	r := apiclient.EnvContractRule{Required: true}
	if strings.HasPrefix(s, "?") {
		r.Required = false
		s = s[1:]
	}
	key, format, _ := strings.Cut(s, "=")
	r.Key, r.Format = strings.TrimSpace(key), strings.TrimSpace(format)
	if r.Key == "" {
		return r, fmt.Errorf("rule %q has no key", s)
	}
	return r, nil
}

func runEnvContractSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env contract set", "print the saved contract as JSON to stdout and nothing else", stderr)
	var rules, secrets stringListFlag
	fs.Var(&rules, "rule", "a rule, [?]KEY[=FORMAT]; repeatable")
	fs.Var(&secrets, "secret", "mark KEY as a secret, so a plain value is reported; repeatable")
	file := fs.String("file", "", "read the rules from a JSON file shaped like the show output")
	add := fs.Bool("add", false, "keep the current rules and add or replace only the given keys")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 || (len(rules) == 0 && *file == "") {
		_, _ = fmt.Fprintf(stderr, "%s: apps env contract set takes one app name and at least one --rule or --file\n", prog)
		return exitUsage
	}
	var next []apiclient.EnvContractRule
	if *file != "" {
		raw, err := os.ReadFile(*file)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: read %s: %v\n", prog, *file, err)
			return exitUsage
		}
		var in apiclient.EnvContractResource
		if err := json.Unmarshal(raw, &in); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %s is not valid contract JSON: %v\n", prog, *file, err)
			return exitUsage
		}
		next = in.Rules
	}
	for _, s := range rules {
		r, err := parseContractRule(s)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitUsage
		}
		next = append(next, r)
	}
	for i := range next {
		for _, k := range secrets {
			if next[i].Key == k {
				next[i].Secret = true
			}
		}
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if *add {
		cur, err := client.GetEnvContract(ctx, fs.Arg(0))
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		next = mergeContractRules(cur.Rules, next)
	}
	res, err := client.PutEnvContract(ctx, fs.Arg(0), next)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printEnvContract(stdout, res) })
}

func mergeContractRules(cur, add []apiclient.EnvContractRule) []apiclient.EnvContractRule {
	idx := map[string]int{}
	out := append([]apiclient.EnvContractRule{}, cur...)
	for i, r := range out {
		idx[r.Key] = i
	}
	for _, r := range add {
		if i, ok := idx[r.Key]; ok {
			out[i] = r
			continue
		}
		idx[r.Key] = len(out)
		out = append(out, r)
	}
	return out
}

func runEnvContractCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env contract check", "print the violations as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: apps env contract check takes exactly one app name\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.CheckEnvContract(context.Background(), fs.Arg(0))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if code := writeScheduledTaskResult(stdout, stderr, of, res, func() { printEnvContractViolations(stdout, res) }); code != exitOK {
		return code
	}
	if len(res.Violations) > 0 {
		return exitAPIError
	}
	return exitOK
}

func printEnvContractViolations(out io.Writer, res apiclient.EnvContractCheckResource) {
	if len(res.Violations) == 0 {
		_, _ = fmt.Fprintln(out, "env contract met")
		return
	}
	for _, v := range res.Violations {
		_, _ = fmt.Fprintf(out, "%-26s %-28s %s\n", v.Kind, v.Key, v.Reason)
	}
}
