package main

import (
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/brand"
)

// errorCodeInfo is one registry row; error_codes_gen.go lists them.
type errorCodeInfo struct {
	Code, Source, Why, Fix string
}

// errorCodeExplanation is the --json shape of `explain <code>`.
type errorCodeExplanation struct {
	Code  string `json:"code"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Next  string `json:"next"`
	Docs  string `json:"docs"`
}

// apiCodeText covers the codes whose registry holds only the value, so the
// server text lives in the handlers; TestExplain_EveryRegisteredCodeHasText fails on a gap.
var apiCodeText = map[string]struct{ why, fix string }{
	"docker_unavailable":    {"Docker is not responding on the server, so anything that needs a container cannot start.", "Check the Docker service on the server, then retry. {prog} doctor shows the server side checks."},
	"timeout":               {"The server gave up waiting on a step before it finished.", "Retry once, and if it repeats check the server load with {prog} doctor."},
	"database_busy":         {"The control plane database was busy and did not answer in time.", "Wait a few seconds and retry; a long running backup or import can hold it."},
	"registry_unreachable":  {"The server could not reach the image registry.", "Check the registry address and the server network, then retry."},
	"internal_error":        {"The server hit an unexpected failure it could not classify.", "Retry, and if it repeats send the request id from the error to the operator."},
	"env_key_invalid":       {"An environment variable name is not valid, names are letters, digits and underscores.", "Rename the key and run the command again."},
	"invalid_service_name":  {"A service name is not valid, names are lowercase letters, digits and dashes.", "Pick a valid name and run the command again."},
	"name_unavailable":      {"The name is already taken by another resource.", "Choose another name, or list what exists with {prog} apps list."},
	"env_dual_home":         {"A key would be both a plain variable and a secret.", "Keep one of them, then set the key again."},
	"bulk_confirm_required": {"The bulk upgrade needs the confirm token from a dry run that matches the current plan.", "Run {prog} apps template-upgrade bulk without --apply first, then pass its confirm token."},
	"bulk_too_many_apps":    {"More apps were selected than one bulk upgrade may touch.", "Narrow the request with --app, or raise templates.bulk_upgrade_max_apps."},
	"emergency_locked":      {"An administrator engaged the emergency lock, so deploys are frozen.", "Ask a root user to run {prog} security lock-status and unlock when the incident is over."},
	"token_ip_not_allowed":  {"This token only works from certain networks and the request came from another address.", "Run the command from an allowed network, or ask the token owner to change its networks."},
}

var codeShapeRe = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)+$`)

func lookupErrorCode(prog, code string) (errorCodeExplanation, bool) {
	for _, c := range registeredErrorCodes {
		if c.Code != code {
			continue
		}
		why, fix := c.Why, c.Fix
		if t, ok := apiCodeText[code]; ok && why == "" {
			why, fix = t.why, t.fix
		}
		exp := errorCodeExplanation{Code: code, Title: strings.ReplaceAll(code, "_", " "), Why: why, Next: strings.ReplaceAll(fix, "{prog}", prog)}
		if exp.Next == "" {
			exp.Next = prog + " doctor"
		}
		if c.Source == "deploy" {
			if b, err := brand.LoadEmbedded(); err == nil && b.DocsURL != "" {
				exp.Docs = strings.TrimRight(b.DocsURL, "/") + "/deploy-failures#" + code
			}
		}
		return exp, true
	}
	return errorCodeExplanation{}, false
}

func knownErrorCodes() []string {
	names := make([]string, 0, len(registeredErrorCodes))
	for _, c := range registeredErrorCodes {
		names = append(names, c.Code)
	}
	sort.Strings(names)
	return names
}

func isKnownErrorCode(code string) bool {
	_, ok := lookupErrorCode(cliProg, code)
	return ok
}

// explainErrorCode handles `explain <code>` and the bare list; handled is false when arg is a resource path.
func explainErrorCode(prog, arg string, asJSON bool, stdout, stderr io.Writer) (code int, handled bool) {
	if arg == "" {
		return listErrorCodes(prog, asJSON, stdout, stderr), true
	}
	if exp, ok := lookupErrorCode(prog, arg); ok {
		if asJSON {
			_ = writeJSONValue(stdout, exp)
			return exitOK, true
		}
		_, _ = fmt.Fprintf(stdout, "CODE:   %s\nWHAT:   %s\nWHY:    %s\nNEXT:   %s\n", exp.Code, exp.Title, exp.Why, exp.Next)
		if exp.Docs != "" {
			_, _ = fmt.Fprintf(stdout, "DOCS:   %s\n", exp.Docs)
		}
		return exitOK, true
	}
	return 0, false
}

// unknownErrorCode is reported only for code-shaped input that no resource path matched.
func unknownErrorCode(prog, arg string, asJSON bool, stdout, stderr io.Writer) (int, bool) {
	if !codeShapeRe.MatchString(arg) {
		return 0, false
	}
	base := newValidationError("unknown error code %s", arg)
	err := withGuidance(base, "no stable error code has this name", prog+" explain")
	if m := closestMatches(knownErrorCodes(), arg); len(m) > 0 {
		err = withGuidance(base, "did you mean "+strings.Join(m, ", ")+"?", prog+" explain "+m[0])
	}
	return reportError(stdout, stderr, asJSON, err), true
}

func listErrorCodes(prog string, asJSON bool, stdout, stderr io.Writer) int {
	rows := make([]map[string]string, 0, len(registeredErrorCodes))
	tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
	for _, name := range knownErrorCodes() {
		exp, _ := lookupErrorCode(prog, name)
		rows = append(rows, map[string]string{"code": name, "title": firstSentence(exp.Why)})
		if !asJSON {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", name, firstSentence(exp.Why))
		}
	}
	if asJSON {
		if err := writeJSONValue(stdout, rows); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	_ = tw.Flush()
	return exitOK
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i > 0 {
		return s[:i+1]
	}
	return s
}

// explainHintLine is the closing line of a failing command's error output, empty for an unknown code.
func explainHintLine(prog, code string) string {
	if code == "" || !isKnownErrorCode(code) {
		return ""
	}
	return "hint:  run " + prog + " explain " + code + " for what it means\n"
}
