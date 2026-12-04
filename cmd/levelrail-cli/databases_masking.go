package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func databasesMaskingUsage(prog string) string {
	// ref: 157121e95271
	return fmt.Sprintf(`Usage:
  %[1]s databases masking show <database> [--json]
  %[1]s databases masking set <database> (--rule [schema.]table.column=transform[:value] ... | --file rules.json | --clear) [--json]

Rules mask anonymized branches and seeded preview copies of a postgres database before any app can
connect. The source database is never changed. "set" replaces the whole rule list. If a rule fails or
names a missing column, the copy is removed and never connected. Agent tokens may only add rules.

Transforms: null, hash, fake_email, fake_name, fixed (fixed takes a value). A --file holds
{"rules":[{"schema":"public","table":"users","column":"email","transform":"fake_email"}]}.

Flags:
  --rule string   one rule, repeatable
  --file string   read the rules from a JSON file
  --clear         remove every rule

Create a masked copy with "%[1]s databases branch create <database> <new-name> --mode anonymized".
`, prog)
}

type maskingRuleFlags []apiclient.MaskingRule

func (f *maskingRuleFlags) String() string { return "" }

// Set parses [schema.]table.column=transform[:value]; names holding dots need --file.
func (f *maskingRuleFlags) Set(s string) error {
	target, spec, ok := strings.Cut(s, "=")
	parts := strings.Split(target, ".")
	if !ok || len(parts) < 2 || len(parts) > 3 {
		return fmt.Errorf("want [schema.]table.column=transform[:value]")
	}
	r := apiclient.MaskingRule{Table: parts[len(parts)-2], Column: parts[len(parts)-1]}
	if len(parts) == 3 {
		r.Schema = parts[0]
	}
	r.Transform, r.Value, _ = strings.Cut(spec, ":")
	*f = append(*f, r)
	return nil
}

var _ flag.Value = (*maskingRuleFlags)(nil)

func runDatabasesMasking(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesMaskingUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesMaskingUsage(prog))
		return exitOK
	case "show", "set":
		return runDatabasesMaskingVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases masking subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, databasesMaskingUsage(prog))
		return exitUsage
	}
}

func runDatabasesMaskingVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := "databases masking " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the masking rules as JSON to stdout and nothing else", stderr)
	var rules maskingRuleFlags
	var file string
	var removeAll bool
	if verb == "set" {
		fs.Var(&rules, "rule", "one rule as [schema.]table.column=transform[:value], repeatable")
		fs.StringVar(&file, "file", "", "read the rules from a JSON file")
		fs.BoolVar(&removeAll, "clear", false, "remove every rule")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesMaskingUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires one database\n\n", prog, cmd)
		fs.Usage()
		return exitUsage
	}
	var req apiclient.SetDatabaseMaskingRequest
	if verb == "set" {
		sources := 0
		for _, used := range []bool{len(rules) > 0, file != "", removeAll} {
			if used {
				sources++
			}
		}
		if sources != 1 {
			return reportError(stdout, stderr, jsonOut, newValidationError("give exactly one of --rule, --file or --clear"))
		}
		req.Rules = append([]apiclient.MaskingRule{}, rules...)
		if file != "" {
			body, err := os.ReadFile(file) //nolint:gosec // the operator names their own rules file
			if err != nil {
				return reportError(stdout, stderr, jsonOut, newValidationError("could not read --file: %v", err))
			}
			if err := json.Unmarshal(body, &req); err != nil || len(req.Rules) == 0 {
				return reportError(stdout, stderr, jsonOut, newValidationError(`--file must be JSON like {"rules":[...]} with at least one rule`))
			}
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var res apiclient.DatabaseMasking
	var err error
	if verb == "set" {
		res, err = client.SetDatabaseMasking(context.Background(), rest[0], req)
	} else {
		res, err = client.GetDatabaseMasking(context.Background(), rest[0])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", cmd, rest[0], err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if !res.Supported {
			_, _ = fmt.Fprintf(stdout, "masking is not available for %s databases\n", res.Engine)
			return
		}
		_, _ = fmt.Fprintf(stdout, "database %q, version %d, %d rules\n", res.Database, res.Version, len(res.Rules))
		for _, r := range res.Rules {
			_, _ = fmt.Fprintf(stdout, "  %s.%s.%s  %s\n", r.Schema, r.Table, r.Column, r.Transform)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
