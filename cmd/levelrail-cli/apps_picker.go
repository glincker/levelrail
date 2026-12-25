package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
)

// pickerInput is a variable so tests can feed answers without a terminal.
var pickerInput io.Reader = os.Stdin

// pickerClient builds a bounded client only when the saved credential may be sent; it never logs in.
func pickerClient(prog string, fs *flag.FlagSet) (*Client, context.Context, context.CancelFunc, bool) {
	lookup := envAliasLookup(rawLookupEnv)
	flagVal := func(name string) string { return flagString(fs, name) }
	profile := resolveProfile(flagVal("profile"), lookup)
	if !savedTokenMayBeSent(prog, flagVal("profile"), flagVal("api-url"), lookup) {
		return nil, nil, nil, false
	}
	token := resolveToken(flagVal("token"), lookup, prog, profile)
	if token == "" {
		return nil, nil, nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), durationEnv(lookup, envCompleteTimeout, defaultCompleteTimeout))
	return NewClient(resolveAPIURL(flagVal("api-url"), lookup, prog, profile), token), ctx, cancel, true
}

func flagString(fs *flag.FlagSet, name string) string {
	if f := fs.Lookup(name); f != nil {
		return f.Value.String()
	}
	return ""
}

// pickerAppNames lists the app names the current credentials can see; tests replace it.
var pickerAppNames = func(prog string, fs *flag.FlagSet) []string {
	client, ctx, cancel, ok := pickerClient(prog, fs)
	if !ok {
		return nil
	}
	defer cancel()
	apps, err := client.ListApps(ctx)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(apps))
	for _, a := range apps {
		names = append(names, a.Name)
	}
	sort.Strings(names)
	return names
}

// pickerDatabaseNames is pickerAppNames for managed databases.
var pickerDatabaseNames = func(prog string, fs *flag.FlagSet) []string {
	client, ctx, cancel, ok := pickerClient(prog, fs)
	if !ok {
		return nil
	}
	defer cancel()
	dbs, err := client.ListDatabases(ctx)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(dbs))
	for _, d := range dbs {
		names = append(names, d.Name)
	}
	sort.Strings(names)
	return names
}

// filterNames keeps the names containing every space-separated word of q, case-insensitively.
func filterNames(names []string, q string) []string {
	words := strings.Fields(strings.ToLower(q))
	var out []string
	for _, n := range names {
		low := strings.ToLower(n)
		match := true
		for _, w := range words {
			if !strings.Contains(low, w) {
				match = false
				break
			}
		}
		if match {
			out = append(out, n)
		}
	}
	return out
}

// pickName shows a filterable numbered list on stderr and reads answers from in.
// A number picks that row, text narrows the list, a single match is taken on Enter.
func pickName(names []string, in io.Reader, stderr io.Writer, label string) (string, bool) {
	rd := bufio.NewReader(in)
	shown := names
	for {
		for i, n := range shown {
			_, _ = fmt.Fprintf(stderr, "  %2d) %s\n", i+1, n)
		}
		_, _ = fmt.Fprintf(stderr, "Pick %s (number or filter text, empty to cancel): ", label)
		line, err := rd.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			if err == nil {
				_, _ = fmt.Fprintln(stderr)
			}
			return "", false
		}
		if n, convErr := strconv.Atoi(line); convErr == nil {
			if n >= 1 && n <= len(shown) {
				return shown[n-1], true
			}
			_, _ = fmt.Fprintf(stderr, "No row %d.\n", n)
			continue
		}
		matches := filterNames(names, line)
		switch len(matches) {
		case 0:
			_, _ = fmt.Fprintf(stderr, "Nothing matches %q.\n", line)
			shown = names
		case 1:
			return matches[0], true
		default:
			shown = matches
		}
		if err != nil {
			return "", false
		}
	}
}

const (
	nameKindApp      = "app"
	nameKindDatabase = "database"
)

// nameKind says which resource a missing positional argument names, or "" when it is neither.
func nameKind(cmdLabel, argsLabel string) string {
	// Purge takes an already deleted app, so the live list would only offer wrong names.
	if cmdLabel == "apps purge" {
		return ""
	}
	switch strings.TrimPrefix(argsLabel, "exactly one ") {
	case "app", "app name", "an app name":
		return nameKindApp
	case "database name", "a database name":
		return nameKindDatabase
	case "<name>":
		if cmdLabel == "databases retire" {
			return nameKindDatabase
		}
	}
	return ""
}

// destructiveVerbs need their own yes after a pick: choosing from a list is not consent.
var destructiveVerbs = map[string]bool{
	"cancel": true, "clear": true, "delete": true, "detach": true, "remove": true,
	"restore": true, "retire": true, "rm": true, "stop": true,
}

func wantsMachineOutput(fs *flag.FlagSet) bool {
	switch outputFormat(flagString(fs, "output")) {
	case outputJSON, "ndjson", "yaml":
		return true
	}
	return flagString(fs, "json") == "true" || flagString(fs, "query") != "" || errorsAsJSON
}

// fillName returns rest unchanged unless the name is missing and the user picks one on a terminal.
func fillName(fs *flag.FlagSet, stderr io.Writer, prog, cmdLabel, argsLabel string, rest []string) []string {
	if len(rest) != 0 {
		return rest
	}
	if name, ok := pickMissingName(fs, stderr, prog, cmdLabel, argsLabel); ok {
		return []string{name}
	}
	return rest
}

// pickMissingName offers the picker on a terminal; in CI mode an app argument still gets the valid names listed.
func pickMissingName(fs *flag.FlagSet, stderr io.Writer, prog, cmdLabel, argsLabel string) (string, bool) {
	kind := nameKind(cmdLabel, argsLabel)
	listOnly := ciMode && kind == nameKindApp && strings.HasPrefix(argsLabel, "exactly one ")
	if kind == "" || (!listOnly && (ciMode || wantsMachineOutput(fs))) {
		return "", false
	}
	list, label := pickerAppNames, "an app"
	if kind == nameKindDatabase {
		list, label = pickerDatabaseNames, "a database"
	}
	names := list(prog, fs)
	if len(names) == 0 {
		return "", false
	}
	if listOnly {
		_, _ = fmt.Fprintf(stderr, "%s: no app given, valid apps: %s\n", prog, strings.Join(names, ", "))
		return "", false
	}
	// One buffered reader for both prompts, so the first does not swallow the second answer.
	in := bufio.NewReader(pickerInput)
	name, ok := pickName(names, in, stderr, label)
	words := strings.Fields(cmdLabel)
	if !ok || !destructiveVerbs[words[len(words)-1]] {
		return name, ok
	}
	_, _ = fmt.Fprintf(stderr, "Run %q on %s? [y/N] ", cmdLabel, name)
	line, _ := in.ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return "", false
	}
	return name, true
}
