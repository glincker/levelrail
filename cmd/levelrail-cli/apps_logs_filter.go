package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/telemetry"
)

type logFilterFlags struct{ grep, level string }

func (f *logFilterFlags) register(fs *flag.FlagSet) {
	// ref: 5fe446fbd8b1
	fs.StringVar(&f.grep, "grep", "", "only lines matching this regular expression; \"(?i)\" ignores case")
	fs.StringVar(&f.level, "level", "", "minimum level: trace, debug, info, warn, error or fatal; lines with no level are left out")
}

// logFilter is the --grep and --level pair; the zero value keeps every line.
type logFilter struct {
	re    *regexp.Regexp
	level string
}

func (f logFilterFlags) build() (logFilter, error) {
	var out logFilter
	if f.grep != "" {
		re, err := regexp.Compile(f.grep)
		if err != nil {
			return out, newValidationError("--grep is not a valid regular expression: %v", err)
		}
		out.re = re
	}
	if strings.TrimSpace(f.level) != "" {
		if out.level = telemetry.NormalizeLevel(f.level); out.level == "" {
			return out, newValidationError("--level must be one of trace, debug, info, warn, error, fatal")
		}
	}
	return out, nil
}

func (f logFilter) active() bool { return f.re != nil || f.level != "" }

// match judges a raw line. Notices from the server itself always pass, so a restart is not hidden.
func (f logFilter) match(stream, line string) bool {
	if stream == "system" {
		return true
	}
	if f.re != nil && !f.re.MatchString(line) {
		return false
	}
	if f.level == "" {
		return true
	}
	e := telemetry.LogEntry{Stream: stream, Message: line}
	// Same rule as stored lines: a JSON line's level comes from its own field.
	if t := strings.TrimSpace(line); strings.HasPrefix(t, "{") && json.Valid([]byte(t)) {
		e.Structured, e.FieldsJSON = true, t
	}
	return telemetry.LevelRank(telemetry.ClassifyLevel(e)) >= telemetry.LevelRank(f.level)
}

// entries applies --grep to stored lines; the level is only checked here for logs the server cannot filter.
func (f logFilter) entries(in []logEntryResource, checkLevel bool) []logEntryResource {
	if !checkLevel {
		f.level = ""
	}
	if !f.active() {
		return in
	}
	out := make([]logEntryResource, 0, len(in))
	for _, e := range in {
		if f.match(e.Stream, e.Message) {
			out = append(out, e)
		}
	}
	return out
}

// followHistory reads the stored lines "--follow --since" starts from, oldest first.
func followHistory(ctx context.Context, client *Client, name string, opts followOptions) ([]logStreamEntry, error) {
	from, to, err := resolveTimeRange(timeRangeFlags{since: opts.since, from: opts.from}, time.Now())
	if err != nil {
		return nil, err
	}
	stored, err := client.QueryAppLogs(ctx, name, apiclient.AppLogQuery{From: from, To: to, Level: opts.filter.level})
	if err != nil {
		return nil, fmt.Errorf("query logs for app %q: %w", name, err)
	}
	stored = tailEntries(opts.filter.entries(stored, false), opts.tail)
	out := make([]logStreamEntry, len(stored))
	for i, e := range stored {
		out[i] = logStreamEntry{Line: e.Message, Stream: e.Stream, At: e.Timestamp.Format(time.RFC3339Nano)}
	}
	return out, nil
}
