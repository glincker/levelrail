package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runNodesProfileCopy implements "nodes apply-settings".
func runNodesProfileCopy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c8e991b1459f
	const label = "nodes apply-settings"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	to := fs.String("to", "", "comma separated target server ids or names")
	sections := fs.String("sections", "", "comma separated: labels,thresholds,guardrails,patch_safety (default all)")
	apply := fs.Bool("apply", false, "apply the changes, without it only a preview is shown")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s nodes apply-settings <source-node-id> --to id1,id2 [--sections labels] [--apply] [flags]\n\nExits 1 when a target server reports an error.\n\nFlags:\n", prog))
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		if fs.Parse(args) == nil {
			fs.Usage()
		}
		return exitUsage
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	split := func(v string) []string {
		return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
	}
	if len(split(*to)) == 0 {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	res, err := client.CopyNodeProfile(ctx, args[0], split(*to), split(*sections), "")
	if err == nil && *apply {
		res, err = client.CopyNodeProfile(ctx, args[0], split(*to), split(*sections), res.Fingerprint)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	code := writeResult(stdout, stderr, of, res, func() {
		for _, t := range res.Targets {
			state := "preview"
			if t.Applied {
				state = "applied"
			} else if t.Error != "" {
				state = "failed: " + t.Error
			}
			_, _ = fmt.Fprintf(stdout, "%s (%s)\n", t.Name, state)
			for _, c := range t.Changes {
				note := ""
				if c.Skipped != "" {
					note = "  skipped, " + c.Skipped
				}
				_, _ = fmt.Fprintf(stdout, "  %s %s: %q -> %q%s\n", c.Section, c.Name, c.Before, c.After, note)
			}
		}
	})
	for _, t := range res.Targets {
		if code == exitOK && t.Error != "" {
			return exitCheckFailed
		}
	}
	return code
}
