package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// notesStdin is where --notes-file - reads from; tests swap it.
var notesStdin io.Reader = os.Stdin

// notesReadLimit stops a runaway pipe; the server enforces the real cap from its settings.
const notesReadLimit = 8 << 20

// optionalString records whether a string flag was given at all, so "" can clear a field.
type optionalString struct {
	set   bool
	value string
}

func (f *optionalString) String() string { return f.value }

func (f *optionalString) Set(s string) error {
	f.value, f.set = s, true
	return nil
}

// readNotesFile reads the notes markdown from a path, or stdin for "-".
func readNotesFile(path string) (string, error) {
	var r io.Reader
	if path == "-" {
		r = notesStdin
	} else {
		f, err := os.Open(path) //nolint:gosec // the operator names the file to upload
		if err != nil {
			return "", fmt.Errorf("read notes file: %w", err)
		}
		defer func() { _ = f.Close() }()
		r = f
	}
	b, err := io.ReadAll(io.LimitReader(r, notesReadLimit+1))
	if err != nil {
		return "", fmt.Errorf("read notes: %w", err)
	}
	if len(b) > notesReadLimit {
		return "", newValidationError("notes are larger than %d bytes", notesReadLimit)
	}
	return string(b), nil
}

// notesUpdate builds the PUT body from the flags, reporting false when no flag was given.
func notesUpdate(desc, owner, notesFile optionalString) (apiclient.ResourceNotesUpdate, bool, error) {
	var u apiclient.ResourceNotesUpdate
	if desc.set {
		d := desc.value
		u.Description = &d
	}
	if owner.set {
		o := owner.value
		u.Owner = &o
	}
	if notesFile.set {
		n, err := readNotesFile(notesFile.value)
		if err != nil {
			return u, false, err
		}
		u.Notes = &n
	}
	return u, desc.set || owner.set || notesFile.set, nil
}

// appGetResult is apps get output: the app plus its description and notes.
type appGetResult struct {
	appResource
	Description string `json:"description,omitempty"`
	Owner       string `json:"owner,omitempty"`
	Notes       string `json:"notes,omitempty"`
	// SelfHeal is nil when the server did not report it.
	SelfHeal *apiclient.AppSelfHealResource `json:"self_heal,omitempty"`
}

func fetchAppNotes(ctx context.Context, client *apiclient.Client, name string) apiclient.ResourceNotes {
	n, err := client.GetResourceNotes(ctx, "apps", name)
	if err != nil {
		return apiclient.ResourceNotes{}
	}
	return n
}

func printAppNotes(out io.Writer, description, owner, notes string) {
	if owner != "" {
		_, _ = fmt.Fprintf(out, "owner: %s\n", safeTerminalText(owner))
	}
	if description != "" {
		_, _ = fmt.Fprintf(out, "description: %s\n", safeTerminalText(description))
	}
	if notes != "" {
		lines := strings.Split(strings.ReplaceAll(notes, "\r\n", "\n"), "\n")
		for i, l := range lines {
			lines[i] = safeTerminalText(strings.ReplaceAll(l, "\t", "    "))
		}
		_, _ = fmt.Fprintf(out, "notes:\n  %s\n", strings.Join(lines, "\n  "))
	}
}

// runDatabasesNotes shows a database's description and notes, or changes them when a flag is given.
func runDatabasesNotes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "databases notes"
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the notes as JSON to stdout and nothing else", stderr)
	var desc, owner, notesFile optionalString
	fs.Var(&owner, "owner", "set who owns it (empty clears it)")
	fs.Var(&desc, "description", "set the one line description (empty clears it)")
	fs.Var(&notesFile, "notes-file", "set the markdown notes from this file, - for stdin")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> [--description TEXT] [--owner TEXT] [--notes-file F|-] [flags]\n\nFlags:\n", prog, label)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, stderr, singleArgCmd{prog, label, "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	update, change, err := notesUpdate(desc, owner, notesFile)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var res apiclient.ResourceNotes
	if change {
		res, err = client.SetResourceNotes(context.Background(), "databases", name, update)
	} else {
		res, err = client.GetResourceNotes(context.Background(), "databases", name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("notes of database %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if res.Description == "" && res.Owner == "" && res.Notes == "" {
			_, _ = fmt.Fprintln(stdout, "no description, owner or notes")
			return
		}
		printAppNotes(stdout, res.Description, res.Owner, res.Notes)
	})
}
