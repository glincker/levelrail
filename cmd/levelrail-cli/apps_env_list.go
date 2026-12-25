package main

import (
	"context"
	"fmt"
	"io"
	"sort"
)

type envListEntry struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Note string `json:"note,omitempty"`
}

type envListResult struct {
	App       string         `json:"app"`
	Variables []envListEntry `json:"variables"`
}

func runAppsEnvList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env list", "print the result as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps env list <name> [flags]\n\nLists variable names, whether each is plain or secret, and its note. Values are never printed.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps env list", "an app name", 1)
	if !ok {
		return exitUsage
	}
	name := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	app, err := client.GetApp(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get app %q: %w", name, err))
	}
	result := envListResult{App: name, Variables: []envListEntry{}}
	seen := map[string]bool{}
	for _, k := range app.SecretEnv {
		seen[k] = true
		result.Variables = append(result.Variables, envListEntry{Name: k, Type: "secret"})
	}
	for k := range app.Env {
		if !seen[k] {
			result.Variables = append(result.Variables, envListEntry{Name: k, Type: "plain"})
		}
	}
	notes := envNotesOrWarn(context.Background(), client, prog, name, stderr)
	for i := range result.Variables {
		result.Variables[i].Note = notes[result.Variables[i].Name]
	}
	sort.Slice(result.Variables, func(i, j int) bool { return result.Variables[i].Name < result.Variables[j].Name })
	return writeScheduledTaskResult(stdout, stderr, of, result, func() {
		for _, v := range result.Variables {
			line := v.Name + "\t" + v.Type
			if v.Note != "" {
				line += "\t" + v.Note
			}
			_, _ = fmt.Fprintln(stdout, line)
		}
	})
}
