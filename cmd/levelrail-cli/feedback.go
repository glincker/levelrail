package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/cliupdate"
)

const (
	envFeedbackURLMax            = "LEVELRAIL_FEEDBACK_URL_MAX"
	defaultFeedbackURLMax        = 2000
	envFeedbackErrorMaxBytes     = "LEVELRAIL_FEEDBACK_ERROR_MAX_BYTES"
	defaultFeedbackErrorMaxBytes = 4096
	feedbackTokenMinLen          = 24
	feedbackTruncatedNote        = "\n(truncated to fit the issue URL)"
	feedbackDiscussionCategory   = "q-a"
)

// Swapped by tests so none opens a real browser or reads the real stdin.
var (
	feedbackOpen                 = openBrowser
	feedbackStdin      io.Reader = os.Stdin
	feedbackStdinPiped           = func(r io.Reader) bool { return !isTerminal(r) }
	feedbackDoctor               = localDoctorReport
)

type feedbackKind struct {
	template    string
	titlePrefix string
	labels      []string
	discussion  bool
}

// Template names and labels match .github/ISSUE_TEMPLATE; questions go to Discussions since blank issues are off.
var feedbackKinds = map[string]feedbackKind{
	"bug":      {template: "bug_report.yml", titlePrefix: "bug: ", labels: []string{"type/fix", "needs-triage"}},
	"idea":     {template: "feature_request.yml", titlePrefix: "feat: ", labels: []string{"type/feature", "needs-triage"}},
	"question": {discussion: true},
}

type feedbackResult struct {
	Kind      string `json:"kind"`
	URL       string `json:"url"`
	Opened    bool   `json:"opened"`
	Truncated bool   `json:"truncated"`
}

func runFeedback(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	kindName := "bug"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		kindName, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet(prog+" feedback", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, feedbackUsage(prog)) }
	title := fs.String("title", "", "issue title")
	printOnly := fs.Bool("print", false, "print the URL instead of opening a browser")
	includeErr := fs.Bool("include-last-error", false, "add the error text piped on stdin, redacted")
	jsonOut := fs.Bool("json", false, "print the URL as JSON to stdout and nothing else")
	templateID := fs.String("template", "", "id of the catalog template the report is about")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprint(stderr, feedbackUsage(prog))
		return exitUsage
	}
	kind, ok := feedbackKinds[kindName]
	if !ok {
		return reportError(stdout, stderr, *jsonOut, newValidationError("unknown feedback kind %q: use bug, idea or question", kindName))
	}

	if *templateID != "" && !feedbackTemplateRe.MatchString(*templateID) {
		return reportError(stdout, stderr, *jsonOut, newValidationError("invalid template id %q: use lowercase letters, digits and hyphens", *templateID))
	}

	lastErr := ""
	if *includeErr {
		if !feedbackStdinPiped(feedbackStdin) {
			_, _ = fmt.Fprintf(stderr, "--include-last-error reads the error from stdin, and nothing was piped in; continuing without it. Example: %s apps deploy web 2>&1 | %s feedback bug --include-last-error\n", prog, prog)
		} else {
			text, err := readFeedbackError(feedbackStdin, lookupEnv)
			if err != nil {
				return reportError(stdout, stderr, *jsonOut, fmt.Errorf("read the piped error: %w", err))
			}
			lastErr = text
		}
	}

	body := feedbackBody(prog, lookupEnv, *templateID, lastErr)
	link, truncated := feedbackURL(feedbackRepoURL(), kind, strings.TrimSpace(*title), body, envInt(lookupEnv, envFeedbackURLMax, defaultFeedbackURLMax))
	res := feedbackResult{Kind: kindName, URL: link, Truncated: truncated}
	if truncated {
		_, _ = fmt.Fprintln(stderr, "the body was truncated to keep the URL short enough for a browser")
	}
	if !*jsonOut && !*printOnly && !ciMode {
		res.Opened = feedbackOpen(context.Background(), link) == nil
	}
	switch {
	case *jsonOut:
		if err := writeJSONValue(stdout, res); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
	case res.Opened:
		_, _ = fmt.Fprintln(stderr, "opened a prefilled issue in your browser: read it before you submit, nothing is sent until you do")
	default:
		_, _ = fmt.Fprintln(stdout, link)
	}
	return exitOK
}

func feedbackRepoURL() string {
	if b, err := brand.LoadEmbedded(); err == nil && b.RepoURL != "" {
		return strings.TrimRight(b.RepoURL, "/")
	}
	return ""
}

func readFeedbackError(r io.Reader, lookupEnv func(string) (string, bool)) (string, error) {
	limit := envInt(lookupEnv, envFeedbackErrorMaxBytes, defaultFeedbackErrorMaxBytes)
	raw, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return "", err
	}
	truncated := len(raw) > limit
	if truncated {
		raw = raw[:limit]
	}
	var lines []string
	for _, l := range strings.Split(strings.ToValidUTF8(string(raw), ""), "\n") {
		l = strings.TrimRight(l, "\r")
		// A shell prompt line is the command line, not the error.
		if t := strings.TrimSpace(l); t == "" || strings.HasPrefix(t, "$ ") || strings.HasPrefix(t, "> ") {
			continue
		}
		lines = append(lines, l)
	}
	text := redactFeedback(strings.Join(lines, "\n"), feedbackKnownValues(lookupEnv))
	if text == "" {
		return "", nil
	}
	mark := "(redacted)"
	if truncated {
		mark = "(redacted, truncated)"
	}
	return mark + "\n" + text, nil
}

// feedbackKnownValues are local strings that must never reach the body, replaced before the patterns run.
func feedbackKnownValues(lookupEnv func(string) (string, bool)) map[string]string {
	known := map[string]string{}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		known[home] = "<path>"
		known[strings.ReplaceAll(home, `\`, "/")] = "<path>"
	}
	if p := resolveProfile("", lookupEnv); p != "" && p != "default" {
		known[p] = "<profile>"
	}
	return known
}

var (
	feedbackTemplateRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	feedbackBearerRe   = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[^\s"']{8,}`)
	feedbackSecretRe   = regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(token|secret|password|passwd|pwd|api[_-]?key|access[_-]?key|private[_-]?key|credential)[A-Za-z0-9_.-]*)(\s*=\s*)("[^"]*"|'[^']*'|\S+)`)
	// The colon form needs a header or JSON shaped key so prose like "unauthorized: token rejected" survives.
	feedbackSecretColonRe = regexp.MustCompile(`(?i)("[A-Za-z0-9_-]*(token|secret|password|key|credential)[A-Za-z0-9_-]*"|\b[A-Za-z0-9]*[_-][A-Za-z0-9_-]*(token|secret|password|key|credential)[A-Za-z0-9_-]*)(\s*:\s*)("[^"]*"|'[^']*'|\S+)`)
	// Exact secret key names with a colon, plus short keys that the substring pattern above would over-match.
	feedbackKeyColonRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|pass|pw|secret|token|api[_-]?key)(\s*:\s*)("[^"]*"|'[^']*'|\S+)`)
	feedbackShortKeyRe = regexp.MustCompile(`(?i)\b(pw|pass)(\s*=\s*)("[^"]*"|'[^']*'|\S+)`)
	feedbackAuthRe     = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization)(\s*[:=]\s*)("[^"]*"|'[^']*'|[A-Za-z]+\s+\S+|\S+)`)
	feedbackFlagRe     = regexp.MustCompile(`(?i)(^|\s)(-p|--?[A-Za-z-]*(?:token|secret|password|passwd|pass|pw|api-?key)[A-Za-z-]*)(\s+|=)("[^"]*"|'[^']*'|\S+)`)
	feedbackEnvRe      = regexp.MustCompile(`\b([A-Z][A-Z0-9_]{2,})=("[^"]*"|'[^']*'|\S+)`)
	feedbackURLRe      = regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>)]+`)
	feedbackEmailRe    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+`)
	feedbackWinPath    = regexp.MustCompile(`\b[A-Za-z]:[\\/][^\s"'<>|]*`)
	feedbackUnixPath   = regexp.MustCompile(`(^|[\s"'(=:])(~?/[^\s"'<>)]+)`)
	feedbackIPv4Re     = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d+)?\b`)
	feedbackIPv6Re     = regexp.MustCompile(`\[[0-9A-Fa-f:]+\](:\d+)?`)
	feedbackHostRe     = regexp.MustCompile(`\b(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?\.)+[A-Za-z]{2,}(:\d+)?\b`)
	feedbackLongRe     = regexp.MustCompile(`[A-Za-z0-9_+/=-]{` + strconv.Itoa(feedbackTokenMinLen) + `,}`)
)

// File names look like host names; these extensions keep "app.yaml" readable.
var feedbackFileExts = map[string]bool{"yaml": true, "yml": true, "json": true, "go": true, "ts": true, "tsx": true, "js": true, "md": true, "txt": true, "toml": true, "env": true, "sh": true, "log": true, "py": true, "exe": true, "lock": true, "mod": true, "sum": true, "conf": true}

func redactFeedback(s string, known map[string]string) string {
	for v, repl := range known {
		s = strings.ReplaceAll(s, v, repl)
	}
	s = feedbackAuthRe.ReplaceAllString(s, "$1$2<redacted>")
	s = feedbackBearerRe.ReplaceAllString(s, "$1 <redacted>")
	s = feedbackFlagRe.ReplaceAllString(s, "$1$2$3<redacted>")
	s = feedbackShortKeyRe.ReplaceAllString(s, "$1$2<redacted>")
	s = feedbackKeyColonRe.ReplaceAllString(s, "$1$2<redacted>")
	s = feedbackSecretRe.ReplaceAllString(s, "$1$3<redacted>")
	s = feedbackSecretColonRe.ReplaceAllString(s, "$1$4<redacted>")
	s = feedbackURLRe.ReplaceAllString(s, "<host>")
	s = feedbackEmailRe.ReplaceAllString(s, "<email>")
	s = feedbackWinPath.ReplaceAllString(s, "<path>")
	s = feedbackUnixPath.ReplaceAllString(s, "$1<path>")
	s = feedbackIPv6Re.ReplaceAllString(s, "<host>")
	s = feedbackIPv4Re.ReplaceAllString(s, "<host>")
	s = feedbackEnvRe.ReplaceAllString(s, "$1=<redacted>")
	s = feedbackHostRe.ReplaceAllStringFunc(s, func(h string) string {
		name := h
		if i := strings.LastIndex(name, ":"); i > 0 {
			name = name[:i]
		}
		if feedbackFileExts[strings.ToLower(name[strings.LastIndex(name, ".")+1:])] {
			return h
		}
		return "<host>"
	})
	return feedbackLongRe.ReplaceAllStringFunc(s, func(t string) string {
		if strings.ContainsAny(t, "0123456789") && strings.IndexFunc(t, unicode.IsLetter) >= 0 {
			return "<redacted>"
		}
		return t
	})
}

// feedbackDoctorSummary keeps check codes and statuses only: messages can name hosts or paths.
func feedbackDoctorSummary(lookupEnv func(string) (string, bool)) string {
	report := feedbackDoctor(context.Background(), lookupEnv)
	parts := make([]string, 0, len(report.Checks))
	for _, c := range report.Checks {
		parts = append(parts, c.Code+" "+c.Status)
	}
	if len(parts) == 0 {
		return "not available"
	}
	return strings.Join(parts, ", ")
}

func feedbackBody(prog string, lookupEnv func(string) (string, bool), templateID, lastErr string) string {
	v := localVersionInfo()
	cli := v.Version
	if v.Commit != "" && v.Commit != unknownBuildInfo && !strings.Contains(cli, v.Commit) {
		cli += " (commit " + v.Commit + ")"
	}
	server := "unknown"
	if dir, err := configDir(prog); err == nil {
		if sv := cliupdate.ServerVersionFor(dir, skewServerURL(prog, lookupEnv)); sv != "" {
			server = sv
		}
	}
	lines := []string{
		"CLI version: " + cli,
		"OS and arch: " + runtime.GOOS + "/" + runtime.GOARCH,
		"Install method: " + feedbackInstallMethod(lookupEnv),
		"Server version: " + server,
		"Local doctor: " + feedbackDoctorSummary(lookupEnv),
	}
	if templateID != "" {
		lines = append(lines, "Template: "+templateID)
	}
	if lastErr != "" {
		lines = append(lines, "", "Last error "+lastErr)
	}
	return strings.Join(lines, "\n")
}

// feedbackInstallMethod names how the binary was installed from its path alone; the path itself never leaves.
func feedbackInstallMethod(lookupEnv func(string) (string, bool)) string {
	exe, err := updateExePath()
	if err != nil || exe == "" {
		return "unknown"
	}
	return installMethodFromPath(exe, lookupEnv)
}

func installMethodFromPath(exe string, lookupEnv func(string) (string, bool)) string {
	p := strings.ToLower(strings.ReplaceAll(exe, `\`, "/"))
	switch {
	case strings.Contains(p, "/scoop/apps/") || strings.Contains(p, "/scoop/shims/"):
		return "scoop"
	case strings.Contains(p, "/microsoft/winget/"):
		return "winget"
	case strings.Contains(p, "/go/bin/"):
		return "go install"
	}
	if m := cliupdate.DetectMethod(exe, lookupEnv); m != cliupdate.MethodBinary {
		return m
	}
	switch {
	case strings.HasPrefix(p, "/usr/bin/"):
		return "system package"
	case strings.Contains(p, "/.local/bin/") || strings.HasPrefix(p, "/usr/local/bin/"):
		return "script"
	}
	return "unknown"
}

// feedbackURL builds the prefilled link and trims the body, then the title, until it fits max.
func feedbackURL(repo string, kind feedbackKind, title, body string, maxLen int) (string, bool) {
	if title == "" {
		title = "short summary"
	}
	truncated := false
	for {
		link := feedbackLink(repo, kind, title, body)
		if len(link) <= maxLen {
			return link, truncated
		}
		over := len(link) - maxLen
		switch {
		case body != "":
			body = strings.TrimSuffix(body, feedbackTruncatedNote)
			body = trimRunes(body, over/3+1)
			if body != "" {
				body += feedbackTruncatedNote
			}
		case title != "":
			title = trimRunes(title, over/3+1)
		default:
			return link, true
		}
		truncated = true
	}
}

func trimRunes(s string, n int) string {
	for ; n > 0 && s != ""; n-- {
		_, size := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-size]
	}
	return s
}

func feedbackLink(repo string, kind feedbackKind, title, body string) string {
	q := url.Values{}
	if kind.discussion {
		q.Set("category", feedbackDiscussionCategory)
		q.Set("title", title)
		q.Set("body", body)
		return repo + "/discussions/new?" + q.Encode()
	}
	q.Set("template", kind.template)
	q.Set("title", kind.titlePrefix+title)
	q.Set("labels", strings.Join(kind.labels, ","))
	if kind.template == "bug_report.yml" {
		q.Set("component", "CLI")
		q.Set("os", runtime.GOOS)
		q.Set("arch", runtime.GOARCH)
	}
	q.Set("context", body)
	return repo + "/issues/new?" + q.Encode()
}

func feedbackUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s feedback [bug|idea|question] [--title TITLE] [--template ID] [--print] [--include-last-error] [--json]

Opens a prefilled GitHub issue (bug or idea) or a Q&A discussion (question) in
your browser. The CLI sends nothing: no telemetry and no network call, and it
writes no file. Read the prefilled text in the browser before you submit.

The body holds the CLI version, OS and architecture, the install method when the
binary's location shows it, the server version this CLI last saw, and the codes
and statuses of the local doctor checks (this machine only). It never holds
tokens, server URLs, host names, profile names, env var values or paths.

With --print, --json, --non-interactive, CI mode or no terminal the URL is
printed instead of opened. The URL is kept under %[2]s characters (default %[3]d);
a longer body is truncated and says so.

Flags:
  --title string          issue title (a short summary)
  --template string       id of the catalog template the report is about
  --print                 print the URL instead of opening a browser
  --include-last-error    add the error text piped on stdin, redacted and capped at
                          %[4]s bytes (default %[5]d), for example:
                          %[1]s apps deploy web 2>&1 | %[1]s feedback bug --include-last-error
  --json                  print {"kind","url","opened","truncated"} to stdout
  -h, --help              show this help
`, prog, envFeedbackURLMax, defaultFeedbackURLMax, envFeedbackErrorMaxBytes, defaultFeedbackErrorMaxBytes)
}
