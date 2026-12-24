package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	kvxFormat    = "levelrail.function-kv/1"
	kvxListPage  = 500
	kvxClipRunes = 60

	kvxNew       = "new"
	kvxChanged   = "changed"
	kvxUnchanged = "unchanged"
	kvxTooLarge  = "too_large"
	kvxRefused   = "refused"

	kvxStored      = "stored"
	kvxSkipped     = "skipped"
	kvxFailed      = "failed"
	kvxUnconfirmed = "unconfirmed"
)

type kvxEntry struct {
	Key        string `json:"key"`
	Value      string `json:"value"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

type kvxNote struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

type kvxDocument struct {
	Format     string     `json:"format"`
	Function   string     `json:"function"`
	ExportedAt time.Time  `json:"exported_at"`
	Keys       []kvxEntry `json:"keys"`
	Skipped    []kvxNote  `json:"skipped,omitempty"`
}

type kvxRow struct {
	Key          string     `json:"key"`
	Action       string     `json:"action"`
	Size         int        `json:"size"`
	OldSize      int        `json:"old_size,omitempty"`
	OldValue     string     `json:"old_value,omitempty"`
	OldExpiresAt *time.Time `json:"old_expires_at,omitempty"`
	Reason       string     `json:"reason,omitempty"`

	entry    kvxEntry
	previous string
}

type kvxResult struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type kvxReport struct {
	Function string         `json:"function"`
	DryRun   bool           `json:"dry_run"`
	Replace  bool           `json:"replace"`
	Counts   map[string]int `json:"counts"`
	Rows     []*kvxRow      `json:"rows"`
	Blocked  string         `json:"blocked,omitempty"`
	Results  []kvxResult    `json:"results,omitempty"`
	Stopped  string         `json:"stopped,omitempty"`
	NotSent  int            `json:"not_sent,omitempty"`
}

// apiStatusOf is the HTTP status the server answered with, 0 when there was no answer.
func apiStatusOf(err error) int {
	// ref: e3e292a5d14c
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}

// stopsRun is true for answers that will repeat for every later request.
func stopsRun(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

// unclearWrite is true when the server may or may not have applied the write.
func unclearWrite(err error) bool {
	var dry *apiclient.DryRunError
	if errors.As(err, &dry) {
		return false
	}
	status := apiStatusOf(err)
	return status == 0 || (status >= 500 && status != http.StatusNotImplemented && status != http.StatusInsufficientStorage)
}

func kvxString(raw json.RawMessage, what string) (string, error) {
	var s string
	if len(raw) == 0 || raw[0] != '"' {
		return "", newValidationError("%s is not text: write it as a JSON string", what)
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", newValidationError("%s: %v", what, err)
	}
	return s, nil
}

func kvxParseList(raw []byte) ([]kvxEntry, error) {
	var items []struct {
		Key        string          `json:"key"`
		Value      json.RawMessage `json:"value"`
		TTLSeconds int             `json:"ttl_seconds"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&items); err != nil {
		return nil, newValidationError("read the list of keys: %v", err)
	}
	out := make([]kvxEntry, 0, len(items))
	for _, it := range items {
		v, err := kvxString(it.Value, fmt.Sprintf("the value of key %q", it.Key))
		if err != nil {
			return nil, err
		}
		out = append(out, kvxEntry{Key: it.Key, Value: v, TTLSeconds: it.TTLSeconds})
	}
	return out, nil
}

// kvxParseObject reads the members one by one, because plain decoding keeps the last of two equal keys in silence.
func kvxParseObject(data []byte) ([]kvxEntry, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, err := dec.Token(); err != nil {
		return nil, newValidationError("not valid JSON: %v", err)
	}
	var order []string
	members := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, newValidationError("not valid JSON: %v", err)
		}
		key, _ := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, newValidationError("not valid JSON: %v", err)
		}
		if _, dup := members[key]; dup {
			return nil, newValidationError("key %q is in the file twice", key)
		}
		order = append(order, key)
		members[key] = raw
	}
	if f, err := kvxString(members["format"], "format"); err == nil && f == kvxFormat && len(members["keys"]) > 0 {
		return kvxParseList(members["keys"])
	}
	out := make([]kvxEntry, 0, len(order))
	for _, k := range order {
		v, err := kvxString(members[k], fmt.Sprintf("the value of key %q", k))
		if err != nil {
			return nil, err
		}
		out = append(out, kvxEntry{Key: k, Value: v})
	}
	return out, nil
}

// kvxParse accepts an export file, an object of key to value, or a list of {key, value, ttl_seconds}.
func kvxParse(data []byte) ([]kvxEntry, error) {
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	if !utf8.Valid(data) {
		return nil, newValidationError("the file is not valid UTF-8 text")
	}
	if !json.Valid(data) {
		return nil, newValidationError("the file is not valid JSON")
	}
	var (
		entries []kvxEntry
		err     error
	)
	switch data[0] {
	case '[':
		entries, err = kvxParseList(data)
	case '{':
		entries, err = kvxParseObject(data)
	default:
		return nil, newValidationError("the file must hold a JSON object or a list")
	}
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		if seen[e.Key] {
			return nil, newValidationError("key %q is in the file twice", e.Key)
		}
		seen[e.Key] = true
	}
	return entries, nil
}

func kvxClip(s string) string {
	s = sanitizeServerText(strings.ReplaceAll(s, "\n", " "))
	if utf8.RuneCountInString(s) <= kvxClipRunes {
		return s
	}
	return string([]rune(s)[:kvxClipRunes]) + "..."
}

func kvxPlan(ctx context.Context, client *Client, name string, entries []kvxEntry, list apiclient.FunctionKVList, replace, showValues bool) (*kvxReport, error) {
	listed := make(map[string]bool, len(list.Keys))
	for _, k := range list.Keys {
		listed[k.Key] = true
	}
	complete := len(list.Keys) >= list.Count
	lim := list.Limits
	rep := &kvxReport{Function: name, Replace: replace, Counts: map[string]int{}, Rows: []*kvxRow{}}
	keys, total := list.Count, list.Bytes
	for _, e := range entries {
		row := &kvxRow{Key: e.Key, Action: kvxNew, Size: len(e.Value), entry: e}
		switch {
		case e.Key == "" || (lim.MaxKeyBytes > 0 && len(e.Key) > lim.MaxKeyBytes):
			row.Action, row.Reason = kvxRefused, fmt.Sprintf("the key is empty or longer than %d bytes", lim.MaxKeyBytes)
		case lim.MaxValueBytes > 0 && len(e.Value) > lim.MaxValueBytes:
			row.Action, row.Reason = kvxTooLarge, fmt.Sprintf("the value is larger than %d bytes", lim.MaxValueBytes)
		case e.TTLSeconds < 0 || (lim.MaxTTLSeconds > 0 && e.TTLSeconds > lim.MaxTTLSeconds):
			row.Action, row.Reason = kvxRefused, fmt.Sprintf("ttl_seconds must be between 0 and %d", lim.MaxTTLSeconds)
		case listed[e.Key] || !complete:
			old, err := client.GetFunctionKV(ctx, name, e.Key)
			if apiStatusOf(err) == http.StatusNotFound {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("read key %q: %w", e.Key, err)
			}
			row.Action, row.OldSize, row.OldExpiresAt, row.previous = kvxChanged, old.Size, old.ExpiresAt, old.Value
			if showValues {
				row.OldValue = kvxClip(old.Value)
			}
			if old.Value == e.Value && (old.ExpiresAt != nil) == (e.TTLSeconds > 0) {
				row.Action = kvxUnchanged
			}
		}
		switch {
		case row.Action == kvxNew:
			keys++
			total += int64(len(e.Key) + len(e.Value))
		case row.Action == kvxChanged && replace:
			total += int64(len(e.Value) - row.OldSize)
		}
		rep.Counts[row.Action]++
		rep.Rows = append(rep.Rows, row)
	}
	switch {
	case lim.MaxKeys > 0 && keys > lim.MaxKeys:
		rep.Blocked = fmt.Sprintf("the store would hold %d keys, the limit is %d", keys, lim.MaxKeys)
	case lim.MaxTotalBytes > 0 && total > lim.MaxTotalBytes:
		rep.Blocked = fmt.Sprintf("the store would hold %d bytes, the limit is %d", total, lim.MaxTotalBytes)
	}
	return rep, nil
}

func (rep *kvxReport) writes() []*kvxRow {
	var out []*kvxRow
	for _, r := range rep.Rows {
		if r.Action == kvxNew || (r.Action == kvxChanged && rep.Replace) {
			out = append(out, r)
		}
	}
	return out
}

// kvxStillAsPlanned reports whether the key is what the plan showed; fresh is nil when the list cannot prove absence.
func kvxStillAsPlanned(ctx context.Context, client *Client, name string, r *kvxRow, fresh map[string]bool) (bool, error) {
	if r.Action == kvxNew && fresh != nil {
		return !fresh[r.Key], nil
	}
	now, err := client.GetFunctionKV(ctx, name, r.Key)
	if apiStatusOf(err) == http.StatusNotFound {
		return r.Action == kvxNew, nil
	}
	if err != nil {
		return false, err
	}
	return r.Action == kvxChanged && now.Value == r.previous && (now.ExpiresAt != nil) == (r.OldExpiresAt != nil), nil
}

// kvxApply writes one key at a time and never resends a write; it returns the error that ended the run.
func kvxApply(ctx context.Context, client *Client, rep *kvxReport) error {
	rows := rep.writes()
	list, err := client.ListFunctionKV(ctx, rep.Function, "", kvxListPage)
	if err != nil {
		rep.Stopped, rep.NotSent = sanitizeServerText(err.Error()), len(rows)
		return err
	}
	var fresh map[string]bool
	if len(list.Keys) >= list.Count {
		fresh = make(map[string]bool, len(list.Keys))
		for _, k := range list.Keys {
			fresh[k.Key] = true
		}
	}
	for i, r := range rows {
		res := kvxResult{Key: r.Key, Status: kvxStored}
		same, err := kvxStillAsPlanned(ctx, client, rep.Function, r, fresh)
		if err != nil {
			rep.Stopped, rep.NotSent = sanitizeServerText(err.Error()), len(rows)-i
			return err
		}
		if !same {
			res.Status, res.Reason = kvxSkipped, "the key changed after the plan was made"
			rep.Results = append(rep.Results, res)
			continue
		}
		err = client.PutFunctionKV(ctx, rep.Function, r.Key, r.entry.Value, time.Duration(r.entry.TTLSeconds)*time.Second)
		if err == nil {
			rep.Results = append(rep.Results, res)
			continue
		}
		res.Status, res.Reason = kvxFailed, sanitizeServerText(err.Error())
		status := apiStatusOf(err)
		var dry *apiclient.DryRunError
		stop := stopsRun(status) || status == http.StatusNotImplemented || status == http.StatusInsufficientStorage || errors.As(err, &dry)
		if unclearWrite(err) {
			back, rerr := client.GetFunctionKV(ctx, rep.Function, r.Key)
			if rerr == nil && back.Value == r.entry.Value && (back.ExpiresAt != nil) == (r.entry.TTLSeconds > 0) {
				res.Status, res.Reason = kvxStored, "confirmed by reading it back"
			} else {
				res.Status, stop = kvxUnconfirmed, true
			}
		}
		rep.Results = append(rep.Results, res)
		if stop {
			rep.Stopped, rep.NotSent = res.Reason, len(rows)-i-1
			return err
		}
	}
	return nil
}

func kvxPrintPlan(out io.Writer, rep *kvxReport) {
	for _, r := range rep.Rows {
		detail := fmt.Sprintf("%d B", r.Size)
		switch {
		case r.Action == kvxChanged:
			detail = fmt.Sprintf("%d B -> %d B", r.OldSize, r.Size)
			if r.OldExpiresAt != nil {
				detail += ", expired at " + r.OldExpiresAt.Format(time.RFC3339) + " before"
			}
			if r.OldValue != "" {
				detail += ", old value: " + r.OldValue
			}
			if !rep.Replace {
				detail += " (kept, pass --replace to overwrite)"
			}
		case r.Reason != "":
			detail = r.Reason
		}
		_, _ = fmt.Fprintf(out, "%-10s %s  %s\n", r.Action, sanitizeServerText(r.Key), detail)
	}
	_, _ = fmt.Fprintf(out, "%d new, %d changed, %d unchanged, %d too large, %d refused; keys only on the server are kept\n",
		rep.Counts[kvxNew], rep.Counts[kvxChanged], rep.Counts[kvxUnchanged], rep.Counts[kvxTooLarge], rep.Counts[kvxRefused])
	if rep.Blocked != "" {
		_, _ = fmt.Fprintf(out, "Nothing can be imported: %s\n", rep.Blocked)
	}
}

func kvxPrintResults(out io.Writer, rep *kvxReport) {
	stored := 0
	for _, r := range rep.Results {
		if r.Status == kvxStored {
			stored++
			continue
		}
		_, _ = fmt.Fprintf(out, "%-11s %s  %s\n", r.Status, sanitizeServerText(r.Key), r.Reason)
	}
	_, _ = fmt.Fprintf(out, "stored %d of %d\n", stored, len(rep.writes()))
	if rep.Stopped != "" {
		_, _ = fmt.Fprintf(out, "stopped, %d not sent: %s\nRun the import again to continue.\n", rep.NotSent, rep.Stopped)
	}
}

// kvxExitCode is the code for a run whose report has already been printed.
func kvxExitCode(rep *kvxReport, stopErr error) int {
	if stopErr != nil {
		return exitCodeForError(stopErr)
	}
	for _, r := range rep.Results {
		if r.Status != kvxStored {
			return exitAPIError
		}
	}
	if rep.Blocked != "" || rep.Counts[kvxTooLarge]+rep.Counts[kvxRefused] > 0 {
		return exitValidation
	}
	return exitOK
}

// runFunctionsKVImport handles "functions kv import <name> <file>".
func runFunctionsKVImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "functions kv import"
	fset, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print the plan and results as one JSON document", stderr)
	replace := fset.Bool("replace", false, "also overwrite keys whose value differs; without it existing keys are kept")
	dryRun := fset.Bool("dry-run", false, "show the plan and write nothing")
	yes := fset.Bool("yes", false, "do not ask for confirmation")
	showValues := fset.Bool("show-values", false, "include the old values, shortened, in the plan")
	fset.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> <file.json> [--replace] [--dry-run] [--yes]\n\nThe file is an export, an object of key to value, or a list of {key, value, ttl_seconds}.\nKeys that are only on the server are never deleted.\n\nFlags:\n", prog, label)
		fset.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fset, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fset.Args()
	if len(rest) != 2 {
		fset.Usage()
		return exitUsage
	}
	name := rest[0]
	data, err := os.ReadFile(rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("read %s: %v", rest[1], err))
	}
	entries, err := kvxParse(data)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The client would resend a PUT on 429 or 503.
	apiclient.WithRetry(apiclient.RetryPolicy{})(client)
	ctx := context.Background()
	list, err := client.ListFunctionKV(ctx, name, "", kvxListPage)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list keys of %q: %w", name, err))
	}
	if !list.Enabled {
		return reportError(stdout, stderr, jsonOut, newValidationError("the key-value store of %q is not enabled; this restarts the function: %s functions kv enable %s", name, prog, name))
	}
	rep, err := kvxPlan(ctx, client, name, entries, list, *replace, *showValues)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	rep.DryRun = *dryRun
	planOut := stdout
	if jsonOut {
		planOut = stderr
	}
	apply := !*dryRun && rep.Blocked == "" && len(rep.writes()) > 0
	if !jsonOut || (apply && !*yes) {
		kvxPrintPlan(planOut, rep)
	}
	var stopErr error
	if apply {
		question := fmt.Sprintf("Write %d key(s) to %q", len(rep.writes()), name)
		if err := confirmAction(os.Stdin, stderr, question, *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		stopErr = kvxApply(ctx, client, rep)
	}
	if code := writeScheduledTaskResult(stdout, stderr, of, rep, func() {
		if apply {
			kvxPrintResults(stdout, rep)
		}
	}); code != exitOK {
		return code
	}
	return kvxExitCode(rep, stopErr)
}

// kvxCollect reads every listed value; nothing is returned if the store cannot be read whole.
func kvxCollect(ctx context.Context, client *Client, name, prefix string) (kvxDocument, error) {
	doc := kvxDocument{Format: kvxFormat, Function: name, ExportedAt: time.Now().UTC(), Keys: []kvxEntry{}}
	list, err := client.ListFunctionKV(ctx, name, prefix, kvxListPage)
	if err != nil {
		return doc, fmt.Errorf("list keys of %q: %w", name, err)
	}
	if len(list.Keys) >= kvxListPage && (prefix != "" || list.Count > len(list.Keys)) {
		return doc, newValidationError("the list stops at %d keys and the store holds %d: export in parts with --prefix, each matching fewer than %d keys", kvxListPage, list.Count, kvxListPage)
	}
	for _, k := range list.Keys {
		// The server's prefix match ignores letter case.
		if !strings.HasPrefix(k.Key, prefix) {
			continue
		}
		v, err := client.GetFunctionKV(ctx, name, k.Key)
		if apiStatusOf(err) == http.StatusNotFound {
			doc.Skipped = append(doc.Skipped, kvxNote{Key: k.Key, Reason: "expired or deleted during the export"})
			continue
		}
		if err != nil {
			return doc, fmt.Errorf("read key %q: %w", k.Key, err)
		}
		if len(v.Value) != v.Size {
			doc.Skipped = append(doc.Skipped, kvxNote{Key: k.Key, Reason: "the value is not text and cannot be exported intact"})
			continue
		}
		e := kvxEntry{Key: k.Key, Value: v.Value}
		if v.ExpiresAt != nil {
			left := int(time.Until(*v.ExpiresAt).Seconds())
			if left <= 0 {
				doc.Skipped = append(doc.Skipped, kvxNote{Key: k.Key, Reason: "expired during the export"})
				continue
			}
			e.TTLSeconds = left
		}
		doc.Keys = append(doc.Keys, e)
	}
	return doc, nil
}

// kvxWriteFile creates path with mode 0600; only force replaces an existing file, through a rename.
func kvxWriteFile(path string, data []byte, force bool) error {
	target := path
	if force {
		target = fmt.Sprintf("%s.%d.tmp", path, time.Now().UnixNano())
	}
	f, err := openSecretFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	err = errors.Join(err, f.Close())
	if err == nil && force {
		err = os.Rename(target, path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(target))
	}
	return nil
}

// runFunctionsKVExport handles "functions kv export <name> --out <file>".
func runFunctionsKVExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "functions kv export"
	fset, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, label, "print what was exported as JSON, without values", stderr)
	out := fset.String("out", "", "file to write, created with mode 0600")
	prefix := fset.String("prefix", "", "only keys starting with this")
	force := fset.Bool("force", false, "overwrite an existing file")
	fset.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <name> --out <file.json> [--prefix p] [--force]\n\nValues can hold passwords or tokens. The file is readable only by you.\n\nFlags:\n", prog, label)
		fset.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fset, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fset, stderr, prog, label, "function name")
	if !ok || *out == "" {
		if ok {
			fset.Usage()
		}
		return exitUsage
	}
	if _, err := os.Lstat(*out); !*force && !errors.Is(err, fs.ErrNotExist) {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s already exists or cannot be checked: pass --force to overwrite it", *out))
	}
	_, _ = fmt.Fprintln(stderr, "Values can hold passwords or tokens. The file is written with mode 0600; keep it out of shared folders and git.")
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	doc, err := kvxCollect(context.Background(), client, name, *prefix)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("encode export: %w", err))
	}
	if err := kvxWriteFile(*out, buf.Bytes(), *force); err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("write %s: %v", *out, err))
	}
	summary := struct {
		File    string    `json:"file"`
		Keys    int       `json:"keys"`
		Skipped []kvxNote `json:"skipped,omitempty"`
	}{*out, len(doc.Keys), doc.Skipped}
	if code := writeScheduledTaskResult(stdout, stderr, of, summary, func() {
		for _, s := range doc.Skipped {
			_, _ = fmt.Fprintf(stdout, "not exported: %s  %s\n", sanitizeServerText(s.Key), s.Reason)
		}
		_, _ = fmt.Fprintf(stdout, "exported %d keys to %s\n", len(doc.Keys), *out)
	}); code != exitOK {
		return code
	}
	if len(doc.Skipped) > 0 {
		return exitCheckFailed
	}
	return exitOK
}
