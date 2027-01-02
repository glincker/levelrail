package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/envrules"
)

const envLintFormats = "text, json or github"

// envLintFinding is one problem in a local env file. It names a key, never a value.
type envLintFinding struct {
	Key     string `json:"key"`
	Line    int    `json:"line,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type envLintResult struct {
	File     string           `json:"file"`
	Findings []envLintFinding `json:"findings"`
}

func envLintUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s env lint <file>... [--format text|json|github] [--json]

Checks dotenv style files offline: key names, duplicate keys, values the server
would refuse, and values that look like credentials. Nothing is sent anywhere.
Findings name the key and line, never the value. Exit 0 when clean, 1 when a
finding is reported, 2 when a file cannot be read.
`, prog)
}

func runEnvLint(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			_, _ = fmt.Fprint(stdout, envLintUsage(prog))
			return exitOK
		}
	}
	fs := flag.NewFlagSet("env lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, envLintUsage(prog)) }
	formatFlag := fs.String("format", "text", "output format: "+envLintFormats)
	jsonOut := fs.Bool("json", false, "print the findings as JSON to stdout and nothing else")
	files, exitCode, ok := parseInterspersed(fs, args)
	if !ok {
		return exitCode
	}
	format := *formatFlag
	if *jsonOut {
		format = "json"
	}
	switch format {
	case "text", "json", "github":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: --format must be %s\n", prog, envLintFormats)
		return exitValidation
	}
	if len(files) == 0 {
		_, _ = fmt.Fprint(stderr, envLintUsage(prog))
		return exitUsage
	}
	lim := secretscan.LimitsFromEnv(lookupEnv)
	results := make([]envLintResult, 0, len(files))
	failed := false
	for _, f := range files {
		raw, err := os.ReadFile(f) //nolint:gosec // the caller names the file on purpose
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: read %s: %v\n", prog, f, err)
			return exitValidation
		}
		res := envLintResult{File: f, Findings: lintEnvFile(raw, lim)}
		failed = failed || len(res.Findings) > 0
		results = append(results, res)
	}
	switch format {
	case "json":
		if err := writeJSONValue(stdout, results); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
	case "github":
		for _, r := range results {
			for _, f := range r.Findings {
				_, _ = fmt.Fprintf(stdout, "::error file=%s,line=%d::%s\n", escapeGitHubProperty(r.File), f.Line, escapeGitHubAnnotation(f.Message))
			}
		}
	default:
		for _, r := range results {
			if len(r.Findings) == 0 {
				_, _ = fmt.Fprintf(stdout, "%s: clean\n", r.File)
				continue
			}
			for _, f := range r.Findings {
				_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", r.File, f.Line, f.Message)
			}
		}
	}
	if failed {
		return exitCheckFailed
	}
	return exitOK
}

// lintEnvFile reads KEY=value lines and returns findings sorted by line.
func lintEnvFile(raw []byte, lim secretscan.Limits) []envLintFinding {
	set := map[string]string{}
	lines := map[string]int{}
	out := []envLintFinding{}
	text := strings.ReplaceAll(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"), "\r\n", "\n")
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.Trim(strings.TrimSpace(line[eq+1:]), `"'`)
		if _, dup := set[key]; dup {
			out = append(out, envLintFinding{Key: key, Line: i + 1, Code: "duplicate_key", Message: fmt.Sprintf("%s is set again; the first at line %d is shadowed", key, lines[key])})
		} else {
			lines[key] = i + 1
		}
		set[key] = val
	}
	res := envrules.Validate(set, envrules.Existing{}, envrules.DefaultPolicy(), envrules.Options{ExistingUnknown: true})
	for _, group := range [][]envrules.Issue{res.Errors, res.Warnings} {
		for _, is := range group {
			out = append(out, envLintFinding{Key: is.Key, Line: lines[is.Key], Code: string(is.Code), Message: is.Message})
		}
	}
	for _, f := range secretscan.ScanEnv(set, lim).Findings {
		out = append(out, envLintFinding{Key: f.Var, Line: lines[f.Var], Code: "secret_shape", Message: fmt.Sprintf("%s looks like a credential (%s); store it as a secret", f.Var, secretscan.RuleDescription(f.RuleID))})
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Line < out[b].Line })
	return out
}
