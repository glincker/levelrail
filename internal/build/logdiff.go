package build

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Output bounds: the diff is a summary to read, not a second copy of the log.
const (
	logDiffMaxContext  = 5
	logDiffMaxLines    = 40
	logDiffMaxPackages = 100
	logDiffMaxLineLen  = 500
)

// LogDivergence is the first line of the bad log the good log never printed.
type LogDivergence struct {
	// Line is 1-based in the bad log.
	Line    int      `json:"line"`
	Text    string   `json:"text"`
	Context []string `json:"context"`
}

// PackageVersionChange is one package whose printed version differs.
type PackageVersionChange struct {
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// LogDiff compares a failed or current build log with a good one.
type LogDiff struct {
	Identical       bool                   `json:"identical"`
	FirstDivergence *LogDivergence         `json:"first_divergence,omitempty"`
	NewWarnings     []string               `json:"new_warnings"`
	NewErrors       []string               `json:"new_errors"`
	ChangedPackages []PackageVersionChange `json:"changed_packages"`
	NewLines        int                    `json:"new_lines"`
	MissingLines    int                    `json:"missing_lines"`
}

var (
	logANSIRe     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	logTimeRe     = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:?\d{2})?\b|\b\d{2}:\d{2}:\d{2}(\.\d+)?\b`)
	logDigestRe   = regexp.MustCompile(`sha(1|256|512)[:-][A-Za-z0-9+/=]{16,}`)
	logHexRe      = regexp.MustCompile(`\b[0-9a-f]{7,64}\b`)
	logDurationRe = regexp.MustCompile(`\b\d+(\.\d+)?\s?(ns|us|ms|s|sec|secs|seconds?|m|min|mins|minutes?)\b`)
	logSizeRe     = regexp.MustCompile(`\b\d+(\.\d+)?\s?(B|kB|KB|MB|GB|KiB|MiB|GiB)(/s)?\b`)
	logStepRe     = regexp.MustCompile(`^#\d+\s+(\d+(\.\d+)?\s+)?`)
	logWarnRe     = regexp.MustCompile(`(?i)\bwarn(ing)?\b|\bdeprecat`)
	logErrorRe    = regexp.MustCompile(`(?i)\berror\b|\berr!|\bfatal\b|\bfailed\b|\bpanic\b`)
	logPackageRes = []*regexp.Regexp{
		// go: downloading module v1.2.3
		regexp.MustCompile(`go: (?:downloading|upgraded|added) (\S+) (v\d[\w.+-]*)`),
		// pip: name==1.2.3
		regexp.MustCompile(`\b([A-Za-z][\w.\[\]-]*)==(\d[\w.+!-]*)`),
		// npm and friends: name@1.2.3, @scope/name@1.2.3
		regexp.MustCompile(`((?:@[\w.-]+/)?[A-Za-z][\w.-]*)@(\d+\.\d+[\w.+-]*)`),
		// apk and apt: Installing name (1.2.3-r0), Setting up name (1.2.3)
		regexp.MustCompile(`(?:Installing|Upgrading|Setting up|Unpacking) ([\w.+-]+)(?::\w+)? \((\d[\w.+:~-]*)`),
	}
)

// normalizeLogLine blanks what differs between two identical builds: times,
// hashes, durations, sizes and BuildKit's step numbers.
func normalizeLogLine(s string) string {
	// ref: 2a172e7aff0a
	s = logANSIRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	s = logStepRe.ReplaceAllString(s, "")
	s = logTimeRe.ReplaceAllString(s, "<time>")
	s = logDigestRe.ReplaceAllString(s, "<hash>")
	s = logHexRe.ReplaceAllString(s, "<hash>")
	s = logDurationRe.ReplaceAllString(s, "<dur>")
	return logSizeRe.ReplaceAllString(s, "<size>")
}

func splitLogLines(in []string) []string {
	out := make([]string, 0, len(in))
	for _, chunk := range in {
		for _, l := range strings.Split(chunk, "\n") {
			if i := strings.LastIndexByte(strings.TrimRight(l, "\r"), '\r'); i >= 0 {
				l = l[i+1:]
			}
			if l = strings.TrimRight(logANSIRe.ReplaceAllString(l, ""), "\r "); l != "" {
				out = append(out, l)
			}
		}
	}
	return out
}

func clipLogLine(s string) string {
	if len(s) <= logDiffMaxLineLen {
		return s
	}
	return strings.ToValidUTF8(s[:logDiffMaxLineLen], "") + "..."
}

func logPackages(lines []string) map[string][]string {
	out := map[string][]string{}
	for _, l := range lines {
		for _, re := range logPackageRes {
			for _, m := range re.FindAllStringSubmatch(l, -1) {
				name, ver := m[1], strings.TrimRight(m[2], ".")
				if !slices.Contains(out[name], ver) {
					out[name] = append(out[name], ver)
				}
			}
		}
	}
	for _, v := range out {
		sort.Strings(v)
	}
	return out
}

func changedPackages(good, bad map[string][]string) []PackageVersionChange {
	out := []PackageVersionChange{}
	names := make([]string, 0, len(good)+len(bad))
	for n := range good {
		names = append(names, n)
	}
	for n := range bad {
		if _, ok := good[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		before, after := strings.Join(good[n], ", "), strings.Join(bad[n], ", ")
		if before != after {
			out = append(out, PackageVersionChange{Name: n, Before: before, After: after})
		}
	}
	if len(out) > logDiffMaxPackages {
		out = out[:logDiffMaxPackages]
	}
	return out
}

// DiffLogs reports where bad departs from good. Lines are compared as a
// multiset after normalisation, so parallel steps printing in another order do
// not read as a change.
func DiffLogs(good, bad []string) LogDiff {
	g, b := splitLogLines(good), splitLogLines(bad)
	seen := map[string]int{}
	for _, l := range g {
		seen[normalizeLogLine(l)]++
	}
	out := LogDiff{NewWarnings: []string{}, NewErrors: []string{}}
	reported := map[string]bool{}
	for i, l := range b {
		n := normalizeLogLine(l)
		if seen[n] > 0 {
			seen[n]--
			continue
		}
		out.NewLines++
		if out.FirstDivergence == nil {
			ctx := []string{}
			for _, c := range b[max(0, i-logDiffMaxContext):i] {
				ctx = append(ctx, clipLogLine(c))
			}
			out.FirstDivergence = &LogDivergence{Line: i + 1, Text: clipLogLine(l), Context: ctx}
		}
		if reported[n] {
			continue
		}
		reported[n] = true
		switch {
		case logErrorRe.MatchString(l) && len(out.NewErrors) < logDiffMaxLines:
			out.NewErrors = append(out.NewErrors, clipLogLine(l))
		case logWarnRe.MatchString(l) && len(out.NewWarnings) < logDiffMaxLines:
			out.NewWarnings = append(out.NewWarnings, clipLogLine(l))
		}
	}
	for _, left := range seen {
		out.MissingLines += left
	}
	out.ChangedPackages = changedPackages(logPackages(g), logPackages(b))
	out.Identical = out.NewLines == 0 && out.MissingLines == 0
	return out
}
