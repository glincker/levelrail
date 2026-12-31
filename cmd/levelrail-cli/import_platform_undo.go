package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func importUndoPath(prog string) (string, error) {
	// ref: 94995640ad8f
	dir, err := configDir(prog)
	if err != nil {
		return "", fmt.Errorf("find the config dir: %w", err)
	}
	return filepath.Join(dir, "platform-import-undo.json"), nil
}

// importUndoRecord is the saved undo file. Older files and --journal input may be the bare record list.
type importUndoRecord struct {
	APIURL  string                           `json:"api_url,omitempty"`
	Records []apiclient.PlatformImportRecord `json:"records"`
}

func parseImportUndo(data []byte) (importUndoRecord, error) {
	var rec importUndoRecord
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		err := json.Unmarshal(data, &rec.Records)
		return rec, err
	}
	err := json.Unmarshal(data, &rec)
	return rec, err
}

// notRemoved keeps every entry the server did not report as removed.
func notRemoved(journal []apiclient.PlatformImportRecord, items []apiclient.PlatformImportUndoItem) []apiclient.PlatformImportRecord {
	removed := map[[3]string]int{}
	for _, it := range items {
		if it.Action == "removed" {
			removed[[3]string{it.Kind, it.Name, it.ID}]++
		}
	}
	var left []apiclient.PlatformImportRecord
	for _, r := range journal {
		k := [3]string{r.Kind, r.Name, r.ID}
		if removed[k] > 0 {
			removed[k]--
			continue
		}
		left = append(left, r)
	}
	return left
}

func writeImportUndo(path string, rec importUndoRecord) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// saveImportUndo keeps what the last apply created; an apply that created nothing keeps the older record.
func saveImportUndo(prog, apiURL string, journal []apiclient.PlatformImportRecord, stderr io.Writer) {
	if len(journal) == 0 {
		return
	}
	path, err := importUndoPath(prog)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(path), 0o700)
	}
	if err == nil {
		err = writeImportUndo(path, importUndoRecord{APIURL: apiURL, Records: journal})
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: warning: the undo record was not saved: %v\n", prog, err)
		return
	}
	_, _ = fmt.Fprintf(stderr, "To remove the backup targets, schedules and channels this run created: %s import platform undo\n", prog)
}

func runImportPlatformUndo(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	flags, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "import platform undo", "print the result as JSON to stdout and nothing else", stderr)
	var journalPath string
	var yes bool
	flags.StringVar(&journalPath, "journal", "", "undo record to use (default: the last import on this machine)")
	flags.BoolVar(&yes, "yes", false, "do not ask before removing")
	flags.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s import platform undo [--journal FILE] [--yes] [flags]\n", prog)
		flags.PrintDefaults()
	}
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(flags, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	if flags.NArg() != 0 {
		return usageError(stderr, prog, "import platform undo takes no arguments")
	}
	explicit := journalPath != ""
	if !explicit {
		path, err := importUndoPath(prog)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		journalPath = path
	}
	data, err := readBoundedFile(journalPath, journalMaxBytes(lookupEnv))
	if errors.Is(err, fs.ErrNotExist) && !explicit {
		return reportError(stdout, stderr, jsonOut, newValidationError("nothing to undo: no import on this machine has created backup targets, schedules or channels"))
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read the undo record: %w", err))
	}
	record, err := parseImportUndo(data)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s is not an undo record: %v", journalPath, err))
	}
	journal := record.Records
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	if record.APIURL != "" && record.APIURL != client.BaseURL() {
		return reportError(stdout, stderr, jsonOut, newValidationError("this undo record is from %s, not %s: pass --api-url or --profile for that server", safeTerminalText(record.APIURL), safeTerminalText(client.BaseURL())))
	}
	_, _ = fmt.Fprintln(stderr, "This removes, when unchanged since the import:")
	for _, r := range journal {
		_, _ = fmt.Fprintf(stderr, "  %s %q\n", r.Kind, r.Name)
	}
	if err := confirmAction(stdin, stderr, "Remove them", yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	items, err := client.UndoPlatformImport(context.Background(), journal)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("undo the import: %w", err))
	}
	left := notRemoved(journal, items)
	if !explicit {
		if len(left) == 0 {
			err = os.Remove(journalPath)
		} else {
			err = writeImportUndo(journalPath, importUndoRecord{APIURL: record.APIURL, Records: left})
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: warning: could not update the undo record: %v\n", prog, err)
		}
	}
	code = writeResult(stdout, stderr, of, items, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tNAME\tACTION\tREASON")
		for _, it := range items {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.Kind, it.Name, it.Action, it.Reason)
		}
		_ = tw.Flush()
	})
	if code == exitOK && len(left) > 0 {
		return exitCheckFailed
	}
	return code
}
