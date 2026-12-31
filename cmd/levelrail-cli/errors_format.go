package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/clistyle"
	"github.com/glincker/levelrail/internal/neterr"
)

// cliError carries the cause and next commands beside the failure, so call
// sites never build "why" and "next" by string concatenation.
type cliError struct {
	Err  error
	Msg  string // display text, falls back to Err
	Why  string
	Next []string
}

func (e *cliError) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *cliError) Unwrap() error { return e.Err }

// withGuidance attaches a cause and next commands without changing the error class or exit code.
func withGuidance(err error, why string, next ...string) error {
	if err == nil {
		return nil
	}
	return &cliError{Err: err, Why: why, Next: next}
}

// errorStyler picks the color depth for w from the process env, --no-color and JSON mode.
func errorStyler(w io.Writer, jsonOut bool) clistyle.Styler {
	textErrorOutput = !jsonOut
	lookup := rawLookupEnv
	if lookup == nil {
		lookup = func(string) (string, bool) { return "", false }
	}
	if hw, ok := w.(*hintWriter); ok {
		w = hw.dst
	}
	mode := clistyle.DetectMode(clistyle.Lookup(lookup), w, clistyle.Options{NoColor: noColorFlag, JSON: jsonOut, CI: ciMode})
	st := clistyle.New(mode, false)
	if activeTheme.Name != "" {
		st = st.WithTheme(activeTheme)
	}
	return st
}

// invokedName rewrites commands written with the full name, for example by the server, into
// the name the person typed. Paths such as the config directory are left alone.
func invokedName(s string) string {
	if cliProg == "" || cliProg == canonicalProg {
		return s
	}
	return strings.ReplaceAll(s, canonicalProg+" ", cliProg+" ")
}

// errorLines is the stable three-label block. Labels are padded so the values align.
func errorHeadLine(st clistyle.Styler, msg string) string {
	return st.Fail("error:") + " " + invokedName(msg) + "\n"
}

func errorTailLines(st clistyle.Styler, why string, next []string) string {
	var b strings.Builder
	if why != "" {
		b.WriteString(st.Muted("why:") + "   " + invokedName(why) + "\n")
	}
	for _, n := range next {
		if n != "" {
			b.WriteString(st.Hint("next:") + "  " + invokedName(n) + "\n")
		}
	}
	return b.String()
}

// renderError writes err as error, why and next lines. Long lines are left to the terminal.
func renderError(w io.Writer, st clistyle.Styler, err error) {
	var ce *cliError
	var why string
	var next []string
	if errors.As(err, &ce) {
		why, next = ce.Why, ce.Next
	}
	_, _ = io.WriteString(w, errorHeadLine(st, err.Error())+errorTailLines(st, why, next))
}

var nextStepRe = regexp.MustCompile(`^next step: run (.+?) to `)

// splitHintLines turns the legacy did-you-mean and next-step hint text into why and next values.
func splitHintLines(hint string) (why string, next []string) {
	for _, line := range strings.Split(strings.TrimSpace(hint), "\n") {
		switch {
		case strings.HasPrefix(line, "did you mean"):
			why = line
		case strings.HasPrefix(line, "next step: "):
			if m := nextStepRe.FindStringSubmatch(line); m != nil {
				next = append(next, m[1])
			} else {
				next = append(next, strings.TrimPrefix(line, "next step: "))
			}
		}
	}
	return why, next
}

// serverOf names the scheme and host the failed request went to.
func serverOf(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
	}
	return ""
}

// transportGuidance explains a request that never got an answer; empty when err is not one.
func transportGuidance(prog string, err error) (msg, why string, next []string, ok bool) {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return "", "", nil, false
	}
	server := serverOf(err)
	if server == "" {
		server = "the server"
	}
	var dns *net.DNSError
	var unknownCA x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var certInvalid x509.CertificateInvalidError
	var verifyErr *tls.CertificateVerificationError
	var recHdr tls.RecordHeaderError
	var nerr net.Error
	switch {
	case neterr.Refused(err):
		why = "connection refused, nothing is listening at that address"
	case errors.As(err, &dns):
		why = fmt.Sprintf("the host name %q did not resolve", dns.Name)
	case errors.As(err, &unknownCA), errors.As(err, &hostErr), errors.As(err, &certInvalid), errors.As(err, &verifyErr):
		why = "the TLS certificate was not trusted, " + innermost(err)
	case errors.As(err, &recHdr):
		why = "the server did not answer with TLS, check http versus https in the URL"
	case errors.As(err, &nerr) && nerr.Timeout():
		why = "no answer before the timeout, the server may be down or blocked on this network"
	case neterr.Reset(err):
		why = "the connection was reset by the server or a proxy"
	default:
		return "", "", nil, false
	}
	next = []string{prog + " doctor"}
	// JSON errors keep the generic text, scripts may match on it.
	if textErrorOutput && neterr.Refused(err) {
		if localWhy, localNext, found := localServerAdvice(prog, server, os.LookupEnv); found {
			why, next = localWhy, []string{localNext}
		}
	}
	return "could not reach " + server, why, next, true
}

func innermost(err error) string {
	for {
		u := errors.Unwrap(err)
		if u == nil {
			return err.Error()
		}
		err = u
	}
}

// statusGuidance covers the refusals that have a known next command, with a one line cause.
func statusGuidance(prog string, apiErr *apiError, inlineNext string) (why string, next []string, ok bool) {
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		if apiErr.StatusCode == http.StatusForbidden && apiErr.Message == "host not allowed" {
			return desktopModeWhy, otherServerCommands(prog), true
		}
		// Its refusal says nothing about our login, so never blame the token.
		if otherServerAt != "" {
			return otherServerAt + " is not a Levelrail server, so no login was checked", []string{prog + " login --api-url https://your-server"}, true
		}
	}
	switch apiErr.StatusCode {
	case http.StatusInsufficientStorage:
		// Both commands clean the control plane only, so the cause says so.
		if apiErr.Code == "node_capacity_critical" {
			return "the app's server is out of room; disk gc cleans only the control plane server, free space on any other server there", []string{
				prog + " disk gc",
				prog + " disk gc --apply",
			}, true
		}
		if apiErr.Code != "low_disk" {
			return "", nil, false
		}
		return "the control plane refused before starting because a disk is nearly full", []string{
			prog + " disk gc",
			prog + " disk gc --apply",
		}, true
	case http.StatusUnauthorized:
		if strings.HasPrefix(apiErr.Message, "not signed in") {
			login := prog + " login"
			if len(pendingSignInFix) > 0 {
				login = strings.Join(pendingSignInFix, " ")
			}
			return "no saved login or token for this profile, a person signs in once; agents and CI pass --token or set " + apiTokenEnvHelp, []string{login}, true
		}
		// Only a request that carried a token gets the rejected-credential next line.
		if inlineNext == "" {
			return "", nil, false
		}
		return "the token was rejected, it may be expired or revoked", []string{inlineNext}, true
	case http.StatusForbidden:
		if apiErr.Firewall != nil {
			why, next := apiErr.Firewall.Explain(prog)
			return why, next, true
		}
		// A refused password or code says nothing about the token's abilities.
		if strings.HasPrefix(apiErr.Code, "step_up_") {
			return "", nil, false
		}
		if strings.Contains(apiErr.Message, "connection check runs probes") {
			return "--check runs probes inside the calling app's container, so it needs root, the same right as exec", []string{
				"leave out --check to list wrong addresses with read access",
				"or pass a root token with " + prog + " --token",
			}, true
		}
		if strings.Contains(apiErr.Message, "needs root") {
			return "this change needs the owner (root); device logins and normal tokens cannot do it", []string{
				"sign in to the dashboard as the owner and use Settings",
				"or create a root token in the dashboard and pass it with " + prog + " --token",
			}, true
		}
		if why, next, ok := tokenRevealGuidance(apiErr, inlineNext); ok {
			return why, next, true
		}
		if len(pendingSignInFix) > 0 {
			return "no login is saved for this profile, so no token was sent", []string{strings.Join(pendingSignInFix, " ")}, true
		}
		why, next := abilityGuidance(prog, os.Args[1:])
		return why, next, true
	case http.StatusNotFound:
		// A message that names a missing resource is a mistyped id, not a version skew.
		if strings.Contains(strings.ToLower(apiErr.Message), "not found") {
			return "", nil, false
		}
		return skewExplanation(prog, rawLookupEnv)
	}
	return "", nil, false
}

// abilityGuidance says how to get more access for the profile and server this command used.
func abilityGuidance(prog string, args []string) (why string, next []string) {
	const lacks = "the token is valid but lacks the ability this call needs"
	lookup := rawLookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	lookup = currentContextLookup(prog, envAliasLookup(lookup))
	profile := resolveProfile(flagValueIn(args, "profile"), lookup)
	source := credentialSource(flagValueIn(args, "token"), prog, profile)
	next = []string{prog + " whoami"}
	switch {
	case strings.HasPrefix(source, "profile "):
		login := loginFix(prog, profile, resolveAPIURL(flagValueIn(args, "api-url"), lookup, prog, profile)) + " --force"
		// A browser approval grants read and deploy; a password sign-in grants what the account holds.
		return lacks, append(next, login, login+" --username NAME")
	case source != "none":
		return lacks + "; it came from " + source + ", so pass a token with more abilities there", next
	}
	return lacks, next
}

// flagValueIn reads --name VALUE or --name=VALUE, "" when absent.
func flagValueIn(args []string, name string) string {
	for i, a := range args {
		if a == "--" {
			break
		}
		flagName, value, inline := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || flagName != name {
			continue
		}
		if inline {
			return value
		}
		if i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

const (
	codeTokenRevealAbility  = "token_reveal_ability"
	codeTokenRevealDisabled = "token_reveal_disabled"
)

func isTokenRevealCode(code string) bool {
	return code == codeTokenRevealAbility || code == codeTokenRevealDisabled
}

// tokenRevealGuidance names what a token still needs before the server asks for the password. A normal login never
// has it, so the dashboard comes first.
func tokenRevealGuidance(apiErr *apiError, dashboard string) (why string, next []string, ok bool) {
	if !isTokenRevealCode(apiErr.Code) {
		return "", nil, false
	}
	abilities := "read:sensitive, write:sensitive and secrets:reveal"
	if dashboard == "" {
		abilities = "read:sensitive and secrets:reveal"
		dashboard = "use the dashboard: it needs no token and asks for your password"
	}
	const setting = "set APP_SECRET_REVEAL_TOKENS=on in the server's environment and restart it"
	if apiErr.Code == codeTokenRevealDisabled {
		return "the token is fine, but this server lets no token work with secret values: APP_SECRET_REVEAL_TOKENS is off, which is the default", []string{
			dashboard, "or " + setting + ", then run this again",
		}, true
	}
	return "a normal login may not work with secret values: that takes a token of your own with the secrets:reveal ability, and root does not include it", []string{
		dashboard,
		"or, signed in to the dashboard, create a token with " + abilities + ", pass it with --token, and " + setting,
	}, true
}
