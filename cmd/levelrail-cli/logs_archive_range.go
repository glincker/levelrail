package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	archiveChunkSuffix = ".ndjson.gz"
	archiveMaxLine     = 16 << 20
	archiveMaxTries    = 5
	archiveMaxWait     = time.Minute
)

// Bounds what one damaged or hostile object can unpack to.
var archiveMaxUnpacked int64 = 1 << 30

type logRangeOptions struct {
	target, app, from, to, grep, out string
	force                            bool
}

type logRangeSpan struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type logRangeFailure struct {
	Key    string `json:"key"`
	Hour   string `json:"hour"`
	Reason string `json:"reason"`
}

type logRangeReport struct {
	App        string            `json:"app"`
	Target     string            `json:"target_id"`
	From       string            `json:"from"`
	To         string            `json:"to"`
	Grep       string            `json:"grep,omitempty"`
	File       string            `json:"file,omitempty"`
	Lines      int64             `json:"lines"`
	Duplicates int64             `json:"duplicates_skipped"`
	Objects    int               `json:"objects_read"`
	NoArchive  []logRangeSpan    `json:"no_archive"`
	Failed     []logRangeFailure `json:"failed"`
	Ignored    []string          `json:"ignored"`
	Complete   bool              `json:"complete"`
	Stale      string            `json:"not_changed,omitempty"`
}

type logChunk struct {
	key   string
	start time.Time
}

func (c logChunk) hour() time.Time { return c.start.Truncate(time.Hour) }

// logRangeWriteError marks a failure of the output, which ends the run.
type logRangeWriteError struct{ err error }

func (e logRangeWriteError) Error() string { return "write the logs: " + e.err.Error() }
func (e logRangeWriteError) Unwrap() error { return e.err }

func parseRangeTime(s string, now time.Time) (time.Time, error) {
	// ref: 4e6e0837280e
	if day, err := time.Parse(time.DateOnly, s); err == nil {
		return day, nil
	}
	t, err := parseTimeArg(s, now)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date (UTC), an RFC3339 timestamp with a time zone, or a duration such as 24h", s)
	}
	return t.UTC(), nil
}

func rangeStamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func runLogsFetchRange(c cliCall, o logRangeOptions) int {
	if o.target == "" || o.app == "" || o.from == "" || o.out == "" {
		return c.invalid("--target, --app, --from and --out are required for a time range")
	}
	toStdout := o.out == "-"
	if toStdout && (c.jsonOut || c.of.Query != "" || c.of.Format != outputTable) {
		return c.invalid("--out - writes the logs to standard output, so it cannot be combined with --json, --output or --query")
	}
	now := time.Now().UTC()
	from, err := parseRangeTime(o.from, now)
	if err != nil {
		return c.invalid("--from: %v", err)
	}
	to := now
	if o.to != "" {
		if to, err = parseRangeTime(o.to, now); err != nil {
			return c.invalid("--to: %v", err)
		}
	}
	if from.After(to) {
		return c.invalid("--from %s is after --to %s", rangeStamp(from), rangeStamp(to))
	}
	if !toStdout {
		if err := checkRangeTarget(o.out, o.force); err != nil {
			return c.fail(err)
		}
	}

	report := logRangeReport{
		App: o.app, Target: o.target, From: rangeStamp(from), To: rangeStamp(to), Grep: o.grep,
		NoArchive: []logRangeSpan{}, Failed: []logRangeFailure{}, Ignored: []string{},
	}
	ctx := context.Background()
	var chunks []logChunk
	if from.Before(to) {
		if chunks, err = listLogChunks(ctx, c, o, from, to, &report); err != nil {
			return c.fail(fmt.Errorf("list archived logs, nothing was written: %w", err))
		}
		report.NoArchive = archiveGaps(chunks, from, to)
	}

	switch {
	case len(chunks) == 0:
	case toStdout:
		err = copyLogChunks(ctx, c, o, chunks, from, to, &report, func(line []byte) error {
			_, werr := fmt.Fprintln(c.stdout, sanitizeServerText(string(line)))
			return werr
		})
	default:
		err = writeLogRangeFile(ctx, c, o, chunks, from, to, &report)
	}
	if err != nil {
		return c.fail(err)
	}
	report.Complete = len(report.Failed) == 0
	// With --force an older file survives a run that wrote nothing.
	if !toStdout && report.File == "" {
		if _, serr := os.Lstat(o.out); serr == nil {
			report.Stale = o.out + " was not changed, it holds an earlier result"
		}
	}

	code := exitOK
	if toStdout {
		printLogRange(c.stderr, report, true)
	} else {
		code = c.render(report, func() { printLogRange(c.stdout, report, false) })
	}
	if code == exitOK && !report.Complete {
		return exitCheckFailed
	}
	return code
}

// checkRangeTarget refuses before any download; publishing checks again.
func checkRangeTarget(out string, force bool) error {
	info, err := os.Lstat(out)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("check %s: %w", out, err)
	case info.IsDir():
		return newValidationError("%s is a folder", out)
	case !force:
		return newValidationError("%s already exists: pass --force to replace it", out)
	case !info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0:
		return newValidationError("%s is not a regular file", out)
	}
	return nil
}

// archiveRetry waits out the API rate limit, which a long range can reach.
func archiveRetry(ctx context.Context, call func() error) error {
	for try := 1; ; try++ {
		err := call()
		var apiErr *apiError
		if try >= archiveMaxTries || !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(max(apiErr.RetryAfter, time.Second), archiveMaxWait)):
		}
	}
}

// listLogChunks reads every page. A chunk never crosses an hour, so earlier
// chunks of the first hour are kept: they can hold lines after from.
func listLogChunks(ctx context.Context, c cliCall, o logRangeOptions, from, to time.Time, report *logRangeReport) ([]logChunk, error) {
	var chunks []logChunk
	cursor, seen := "", map[string]bool{}
	first := from.Truncate(time.Hour)
	for {
		var objects []string
		var next string
		err := archiveRetry(ctx, func() error {
			page, err := c.client.ListLogArchiveObjects(ctx, o.target, o.app, cursor)
			if err != nil {
				return err
			}
			objects, next = objects[:0], page.Next
			for _, obj := range page.Objects {
				objects = append(objects, obj.Key)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		for _, key := range objects {
			digits, ok := strings.CutSuffix(path.Base(key), archiveChunkSuffix)
			ns, perr := strconv.ParseInt(digits, 10, 64)
			if !ok || perr != nil {
				report.Ignored = append(report.Ignored, sanitizeServerText(key))
				continue
			}
			if start := time.Unix(0, ns).UTC(); !start.Before(first) && start.Before(to) {
				chunks = append(chunks, logChunk{key: key, start: start})
			}
		}
		if next == "" {
			break
		}
		if seen[next] {
			return nil, newValidationError("the server listing does not end, so the range would be incomplete")
		}
		seen[next], cursor = true, next
	}
	slices.SortFunc(chunks, func(a, b logChunk) int {
		if n := a.start.Compare(b.start); n != 0 {
			return n
		}
		return strings.Compare(a.key, b.key)
	})
	return slices.CompactFunc(chunks, func(a, b logChunk) bool { return a.key == b.key }), nil
}

// archiveGaps returns the parts of [from, to) in hours that hold no object.
func archiveGaps(chunks []logChunk, from, to time.Time) []logRangeSpan {
	gaps := []logRangeSpan{}
	at := from
	for _, chunk := range chunks {
		if hour := chunk.hour(); hour.After(at) {
			gaps = append(gaps, logRangeSpan{From: rangeStamp(at), To: rangeStamp(hour)})
		}
		if end := chunk.hour().Add(time.Hour); end.After(at) {
			at = end
		}
	}
	if at.Before(to) {
		gaps = append(gaps, logRangeSpan{From: rangeStamp(at), To: rangeStamp(to)})
	}
	return gaps
}

// writeLogRangeFile publishes the file only when every object was read, so a
// broken download never leaves a file that looks complete.
func writeLogRangeFile(ctx context.Context, c cliCall, o logRangeOptions, chunks []logChunk, from, to time.Time, report *logRangeReport) (err error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("temp name: %w", err)
	}
	tmp := o.out + "." + hex.EncodeToString(suffix[:]) + ".partial"
	f, err := openSecretFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return fmt.Errorf("create a file next to %s: %w", o.out, err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = f.Close()
		}
		if rerr := os.Remove(tmp); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove the partial file: %w", rerr))
		}
	}()

	buf := bufio.NewWriter(f)
	var w io.Writer = buf
	var zw *gzip.Writer
	if strings.HasSuffix(o.out, ".gz") {
		zw = gzip.NewWriter(buf)
		w = zw
	}
	err = copyLogChunks(ctx, c, o, chunks, from, to, report, func(line []byte) error {
		if _, werr := w.Write(line); werr != nil {
			return werr
		}
		_, werr := w.Write([]byte{'\n'})
		return werr
	})
	if err != nil || len(report.Failed) > 0 || report.Lines == 0 {
		return err
	}
	if zw != nil {
		if err := zw.Close(); err != nil {
			return logRangeWriteError{err}
		}
	}
	if err := errors.Join(buf.Flush(), f.Sync()); err != nil {
		return logRangeWriteError{err}
	}
	closed = true
	if err := f.Close(); err != nil {
		return logRangeWriteError{err}
	}
	if err := publishRangeFile(tmp, o.out, o.force); err != nil {
		return err
	}
	report.File = o.out
	return nil
}

func publishRangeFile(tmp, out string, force bool) error {
	if !force {
		// Link fails on an existing name; rename is for filesystems without links.
		if err := os.Link(tmp, out); err == nil {
			return nil
		}
		if err := checkRangeTarget(out, false); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, out); err != nil {
		return fmt.Errorf("write %s: %w", out, err)
	}
	return nil
}

// copyLogChunks handles one object at a time. Overlapping dumps store a line
// twice, so lines already written from an earlier object of the hour are skipped.
func copyLogChunks(ctx context.Context, c cliCall, o logRangeOptions, chunks []logChunk, from, to time.Time, report *logRangeReport, emit func([]byte) error) error {
	written := map[[sha256.Size]byte]bool{}
	for i, chunk := range chunks {
		if i > 0 && !chunk.hour().Equal(chunks[i-1].hour()) {
			clear(written)
		}
		more := i+1 < len(chunks) && chunk.hour().Equal(chunks[i+1].hour())
		fresh := [][sha256.Size]byte{}
		var data []byte
		err := archiveRetry(ctx, func() (err error) {
			data, err = c.client.DownloadLogArchiveObject(ctx, o.target, chunk.key)
			return err
		})
		var apiErr *apiError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden) {
			return fmt.Errorf("download archived logs, no file was written: %w", err)
		}
		if err == nil {
			err = readLogChunk(data, func(line []byte, resource, message string, at time.Time) error {
				if resource != "service:"+o.app || at.Before(from) || !at.Before(to) || !strings.Contains(message, o.grep) {
					return nil
				}
				sum := sha256.Sum256(line)
				if written[sum] {
					report.Duplicates++
					return nil
				}
				if more {
					fresh = append(fresh, sum)
				}
				if werr := emit(line); werr != nil {
					return logRangeWriteError{werr}
				}
				report.Lines++
				return nil
			})
		}
		var writeErr logRangeWriteError
		if errors.As(err, &writeErr) {
			return err
		}
		if err != nil {
			report.Failed = append(report.Failed, logRangeFailure{
				Key: sanitizeServerText(chunk.key), Hour: rangeStamp(chunk.hour()), Reason: sanitizeServerText(err.Error()),
			})
		} else {
			report.Objects++
		}
		for _, sum := range fresh {
			written[sum] = true
		}
	}
	return nil
}

func readLogChunk(data []byte, line func(raw []byte, resource, message string, at time.Time) error) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("damaged object: %w", err)
	}
	defer func() { _ = zr.Close() }()
	limited := &io.LimitedReader{R: zr, N: archiveMaxUnpacked + 1}
	sc := bufio.NewScanner(limited)
	sc.Buffer(make([]byte, 64<<10), archiveMaxLine)
	for sc.Scan() {
		if limited.N <= 0 {
			break
		}
		var entry struct {
			Resource string `json:"resource"`
			Time     string `json:"ts"`
			Message  string `json:"message"`
		}
		if err := json.Unmarshal(sc.Bytes(), &entry); err != nil {
			return fmt.Errorf("damaged object: %w", err)
		}
		at, err := time.Parse(time.RFC3339Nano, entry.Time)
		if err != nil {
			return errors.New("damaged object: a line has no valid time")
		}
		if err := line(sc.Bytes(), entry.Resource, entry.Message, at); err != nil {
			return err
		}
	}
	if limited.N <= 0 {
		return fmt.Errorf("the object unpacks to more than %d bytes", archiveMaxUnpacked)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("damaged object: %w", err)
	}
	return nil
}

func printLogRange(w io.Writer, r logRangeReport, toStdout bool) {
	noFile := ", no file was written"
	if toStdout {
		noFile = ""
	}
	_, _ = fmt.Fprintf(w, "range %s (inclusive) to %s (exclusive), app %s\n", r.From, r.To, r.App)
	_, _ = fmt.Fprintf(w, "%d lines from %d objects, %d duplicate lines skipped\n", r.Lines, r.Objects, r.Duplicates)
	for _, gap := range r.NoArchive {
		_, _ = fmt.Fprintf(w, "no archive from %s to %s (no logs, or not archived)\n", gap.From, gap.To)
	}
	for _, f := range r.Failed {
		_, _ = fmt.Fprintf(w, "could not read the hour %s, object %s: %s\n", f.Hour, f.Key, f.Reason)
	}
	for _, key := range r.Ignored {
		_, _ = fmt.Fprintf(w, "ignored, not an archive object: %s\n", key)
	}
	switch {
	case r.From == r.To:
		_, _ = fmt.Fprintln(w, "the range is empty")
	case len(r.Failed) > 0:
		_, _ = fmt.Fprintf(w, "INCOMPLETE: some of the range could not be read%s\n", noFile)
	case r.Lines == 0 && r.Grep != "":
		_, _ = fmt.Fprintf(w, "no archived lines in this range match --grep%s\n", noFile)
	case r.Lines == 0:
		_, _ = fmt.Fprintf(w, "no archived lines in this range%s\n", noFile)
	case r.File != "":
		_, _ = fmt.Fprintf(w, "wrote %s\n", r.File)
	}
	if r.Stale != "" {
		_, _ = fmt.Fprintln(w, r.Stale)
	}
}
