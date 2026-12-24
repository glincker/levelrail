package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/diagbundle"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/kit/untrusted"
)

const (
	explainMaxBytesEnv     = "LEVELRAIL_EXPLAIN_MAX_BYTES"
	explainDefaultMaxBytes = 1 << 20
	explainLineBytes       = 300
	explainSearchBytes     = 80

	explainPhaseBuild   = "build"
	explainPhaseRuntime = "runtime"
)

var (
	// Command line credentials and long opaque strings, which the key=value rules miss.
	explainSecretFlag = regexp.MustCompile(`(?i)((?:^|\s)(?:-p|--?[a-z-]*(?:password|passwd|token|secret|api-?key))(?:[ \t]+|=))("[^"]*"|'[^']*'|\S+)`)
	explainOpaque     = regexp.MustCompile(`[A-Za-z0-9+_-]{32,}={0,2}`)
	// Only text that is inert inside double quotes in a shell is offered back as a command.
	explainSearchable = regexp.MustCompile(`^[A-Za-z0-9 .,:_/=+()\[\]-]+$`)
)

type explainMatch struct {
	Phase string `json:"phase,omitempty"`
	Code  string `json:"code"`
	Cause string `json:"cause"`
	Fix   string `json:"fix"`
	Line  string `json:"line,omitempty"`
	Docs  string `json:"docs,omitempty"`
}

type explainTextResult struct {
	Matches   []explainMatch `json:"matches"`
	Truncated bool           `json:"truncated,omitempty"`
}

type explainInput struct {
	data      []byte
	truncated bool
	typed     bool
}

// splitExplainText pulls out pasted text that starts with "-" so it is not parsed (and echoed) as a flag.
func splitExplainText(args []string) (rest, texts []string) {
	// ref: f6e98f40ca29
	for _, a := range args {
		name, _, found := strings.Cut(a, " ")
		if !found {
			name, _, found = strings.Cut(a, "\n")
		}
		if found && strings.HasPrefix(a, "-") && !strings.Contains(name, "=") {
			texts = append(texts, a)
			continue
		}
		rest = append(rest, a)
	}
	return rest, texts
}

// isExplainText reports whether arg is error text rather than a code or a resource path.
func isExplainText(arg string) bool {
	return arg == "-" || strings.IndexFunc(arg, unicode.IsSpace) >= 0
}

// readTail keeps the last limit bytes of r, so memory stays bounded for any input size.
func readTail(r io.Reader, limit int) (data []byte, truncated bool, err error) {
	chunk := make([]byte, 32*1024)
	for {
		n, rerr := r.Read(chunk)
		data = append(data, chunk[:n]...)
		if len(data) > 2*limit {
			data = append(data[:0], data[len(data)-limit:]...)
			truncated = true
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return nil, false, rerr
		}
	}
	if len(data) > limit {
		data = data[len(data)-limit:]
		truncated = true
	}
	// A cut can leave half a line, which may be the unrecognizable end of a secret.
	if truncated {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return data, truncated, nil
}

func readExplainInput(file, arg string, lookupEnv func(string) (string, bool)) (explainInput, error) {
	limit := explainDefaultMaxBytes
	if lookupEnv != nil {
		if v, ok := lookupEnv(explainMaxBytesEnv); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				limit = n
			}
		}
	}
	var src io.Reader
	typed := false
	switch {
	case file == "-" || (file == "" && arg == "-"):
		src = stdinSource
	case file != "":
		f, err := os.Open(file) //nolint:gosec // the user names their own file
		if err != nil {
			return explainInput{}, newValidationError("cannot read the file: %v", err)
		}
		defer func() { _ = f.Close() }()
		src = f
	default:
		src, typed = strings.NewReader(arg), true
	}
	data, truncated, err := readTail(src, limit)
	if err != nil {
		return explainInput{}, newValidationError("cannot read the input: %v", err)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return explainInput{}, newValidationError("the input looks like a binary file, pass a text log")
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return explainInput{}, newValidationError("the input is empty")
	}
	return explainInput{data: data, truncated: truncated, typed: typed}, nil
}

// maskExplainText masks secret-looking values in text that is about to be printed.
func maskExplainText(s string) string {
	s = untrusted.Redact(diagbundle.RedactText(s))
	s = explainSecretFlag.ReplaceAllString(s, "${1}"+untrusted.Redacted)
	return explainOpaque.ReplaceAllStringFunc(s, func(m string) string {
		if strings.ContainsAny(m, "0123456789") {
			return untrusted.Redacted
		}
		return m
	})
}

// classifyText runs both rule sets, since pasted text does not say whether it came from a build or a running app.
func classifyText(lines []string, opts failure.Options) []explainMatch {
	var out []explainMatch
	for _, phase := range []string{explainPhaseBuild, explainPhaseRuntime} {
		in := failure.Input{Status: "failed", LogLines: lines}
		if phase == explainPhaseBuild {
			in.FailingStep = explainPhaseBuild
		}
		f, ok := failure.Classify(in, opts)
		if !ok || f.Code == failure.CodeUnknown {
			continue
		}
		line, _ := failure.MatchedLine(f.Code, lines)
		m := explainMatch{
			Phase: phase, Code: f.Code, Cause: maskExplainText(f.Cause), Fix: maskExplainText(f.SuggestedFix), Docs: f.DocsURL,
			Line: untrusted.Truncate(maskExplainText(strings.TrimSpace(line)), explainLineBytes),
		}
		if len(out) == 1 && out[0].Code == m.Code {
			out[0].Phase = ""
			continue
		}
		out = append(out, m)
	}
	return out
}

func explainSearchCommand(prog string, in explainInput) string {
	query := "<the error message>"
	text := strings.TrimSpace(string(in.data))
	// Only what the user typed is repeated, and only when masking finds nothing in it.
	if in.typed && len(text) <= explainSearchBytes && explainSearchable.MatchString(text) && maskExplainText(text) == text {
		query = text
	}
	return fmt.Sprintf("%s search %q", prog, query)
}

func runExplainText(prog string, in explainInput, format outputFormat, query string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// Keys span lines, so they are masked before the text is split.
	lines := strings.Split(untrusted.RedactKeyBlocks(untrusted.Clean(string(in.data))), "\n")
	res := explainTextResult{Matches: classifyText(lines, failure.OptionsFromEnv(lookupEnv)), Truncated: in.truncated}
	if res.Matches == nil {
		res.Matches = []explainMatch{}
	}
	if in.truncated {
		_, _ = fmt.Fprintf(stderr, "%s: the input was large, only its end was read (%s raises the limit)\n", prog, explainMaxBytesEnv)
	}
	human := func() {
		if len(res.Matches) == 0 {
			_, _ = fmt.Fprintf(stdout, "No known cause matches this text.\nNEXT:   %s\n", explainSearchCommand(prog, in))
			return
		}
		for i, m := range res.Matches {
			if i > 0 {
				_, _ = fmt.Fprintln(stdout)
			}
			if len(res.Matches) > 1 {
				label := "if this is from a build"
				if m.Phase == explainPhaseRuntime {
					label = "if this is from a running app"
				}
				_, _ = fmt.Fprintf(stdout, "%s:\n", label)
			}
			_, _ = fmt.Fprintf(stdout, "CODE:   %s\nCAUSE:  likely: %s\nFIX:    %s\n", m.Code, m.Cause, m.Fix)
			if m.Line != "" {
				_, _ = fmt.Fprintf(stdout, "LINE:   %s\n", m.Line)
			}
			if m.Docs != "" {
				_, _ = fmt.Fprintf(stdout, "DOCS:   %s\n", m.Docs)
			}
		}
	}
	if err := renderResult(stdout, format, query, res, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if len(res.Matches) == 0 {
		return exitCheckFailed
	}
	return exitOK
}
