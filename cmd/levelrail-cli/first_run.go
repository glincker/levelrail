package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
	"github.com/glincker/levelrail/internal/cliupdate"
)

const firstRunDoneFile = "first-run-done"

// setupLogin is a seam so tests drive the flow without a server.
var setupLogin = runAuthLogin

func setupFlowUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s setup [--api-url URL] [--profile NAME] [--device] [--code CODE] [--access ip|domain|tunnel [--domain D]]

Asks for the server URL, signs in, pins the server and prints three next steps.
With --api-url, or without a terminal, it never prompts.
`, prog)
}

// runSetupFlow is the guided first run. It talks only to the server URL the user gave:
// no update check, no telemetry, no release feed.
func runSetupFlow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader, interactive, tty bool) int {
	fs := flag.NewFlagSet(prog+" setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	apiURL := fs.String("api-url", "", "control plane base URL")
	profileFlag := fs.String("profile", "", "named credentials profile")
	device := fs.Bool("device", false, "sign in with the device code flow")
	code := fs.String("code", "", "pairing code from the dashboard")
	access := fs.String("access", "", "how this server is reached: ip, domain or tunnel")
	domain := fs.String("domain", "", "domain for --access domain")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, setupFlowUsage(prog)) }
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	profile := resolveProfile(*profileFlag, lookupEnv)
	target := strings.TrimSpace(*apiURL)
	if target == "" {
		if !interactive {
			_, _ = fmt.Fprintf(stderr, "%s setup: pass --api-url when there is no terminal\n", prog)
			return exitUsage
		}
		def := knownServerURL(prog, profile, lookupEnv)
		printServerURLPrompt(stderr, def)
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		target = strings.TrimSpace(line)
		if target == "" {
			target = def
		}
		if target == "" {
			_, _ = fmt.Fprintf(stderr, "%[1]s setup: no server URL. next: %[1]s setup --api-url https://your-server\n", prog)
			return exitUsage
		}
	}
	target, err := normalizeServerURL(target)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s setup: %s\n", prog, err)
		return exitUsage
	}
	loginArgs := firstRunLoginArgs(target, profile)
	if *device && !containsString(loginArgs, "--device") {
		loginArgs = append(loginArgs, "--device")
	}
	if *code != "" {
		loginArgs = append(loginArgs, "--code", *code)
	}
	if rc := setupLogin(prog, loginArgs, stdout, stderr, lookupEnv, stdin); rc != exitOK {
		return rc
	}
	creds, err := readCredentialsFile(prog, profile)
	if err == nil && creds.InstanceID != "" {
		_, _ = fmt.Fprintf(stdout, "Pinned server %s (fingerprint %s)\n", target, creds.Fingerprint)
	}
	printFirstRunLogo(prog, target, stdout, lookupEnv, tty)
	switch {
	case *access != "":
		setArgs := []string{"set", "--mode", *access, "--domain", *domain, "--api-url", target, "--profile", profile}
		if rc := runSetupAccess(prog, setArgs, stdout, stderr, lookupEnv, stdin, false); rc != exitOK {
			return rc
		}
	case interactive && creds.Token != "":
		offerAccessSetup(prog, target, profile, stdin, stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stdout, "Next steps:\n  %[1]s doctor   check this machine and the server\n  %[1]s up       deploy the app in this folder\n  %[1]s ls       list your apps\n", prog)
	if creds.Token != "" {
		printFirstRunNextStep(prog, apiClientFromFlags(prog, target, creds.Token, profile, lookupEnv), stdout)
	}
	return exitOK
}

// printFirstRunNextStep adds what the checklist says is next; a server that cannot answer adds nothing.
func printFirstRunNextStep(prog string, client *Client, out io.Writer) {
	g, err := client.GetSetupGuide(context.Background())
	if err != nil {
		return
	}
	s, ok := findSetupStep(g, g.NextStep)
	if !ok {
		return
	}
	run := setupCommand(prog, s.ID)
	if run == "" {
		run = prog + " setup next"
	}
	_, _ = fmt.Fprintf(out, "On the setup checklist: %s\n  %s\n", setupTitle(s), run)
}

// printFirstRunLogo shows the medium logo once per machine, only at a terminal.
func printFirstRunLogo(prog, serverURL string, out io.Writer, lookupEnv func(string) (string, bool), tty bool) {
	dir, err := configDir(prog)
	marker := ""
	if err == nil {
		marker = filepath.Join(dir, firstRunDoneFile)
	}
	_, statErr := os.Stat(marker)
	size, ok := clistyle.ShowLogo(clistyle.LogoState{
		Context: clistyle.CtxFirstRun, CI: ciMode, IsTTY: tty,
		NoBanner:     envSet(lookupEnv, "LEVELRAIL_NO_BANNER"),
		FirstRunDone: marker != "" && statErr == nil,
	})
	if !ok {
		return
	}
	mode := clistyle.DetectModeTTY(clistyle.Lookup(lookupEnv), tty, clistyle.Options{CI: ciMode})
	if size == clistyle.LogoMedium {
		info := bannerInfo(prog, serverURL)
		_, _ = io.WriteString(out, clistyle.BannerString(mode, false, true, info))
	} else {
		_ = clistyle.RenderLogo(out, size, mode, false, true)
	}
	if marker != "" && os.MkdirAll(dir, 0o700) == nil {
		_ = os.WriteFile(marker, []byte("1\n"), 0o600)
	}
}

const logoShownFile = "logo-shown-version"

// writerIsTTY sees through the pager, which only wraps a real terminal.
var writerIsTTY = writerTTY

func writerTTY(w io.Writer) bool {
	switch v := w.(type) {
	case *lazyPager:
		return true
	case *hintWriter:
		return writerTTY(v.dst)
	case *os.File:
		return isTerminal(v)
	}
	return false
}

// printLogo prints the compact mark above human output when the context and terminal allow it.
func printLogo(out io.Writer, lookupEnv func(string) (string, bool), s clistyle.LogoState) bool {
	s.CI = ciMode
	s.IsTTY = writerIsTTY(out)
	s.NoBanner = envSet(lookupEnv, "LEVELRAIL_NO_BANNER")
	size, ok := clistyle.ShowLogo(s)
	if !ok {
		return false
	}
	mode := clistyle.DetectModeTTY(clistyle.Lookup(lookupEnv), true, clistyle.Options{CI: ciMode})
	return clistyle.RenderLogo(out, size, mode, false, clistyle.UnicodeOK(clistyle.Lookup(lookupEnv))) == nil
}

// printUpdateLogo shows the mark once per installed version.
func printUpdateLogo(prog, current string, out io.Writer, lookupEnv func(string) (string, bool)) {
	dir, err := configDir(prog)
	if err != nil {
		return
	}
	marker := filepath.Join(dir, logoShownFile)
	last, _ := os.ReadFile(marker) //nolint:gosec // fixed name inside the CLI config dir
	shown := printLogo(out, lookupEnv, clistyle.LogoState{
		Context: clistyle.CtxUpdateDone, CurrentVersion: current, LastLogoShown: strings.TrimSpace(string(last)),
	})
	if shown && os.MkdirAll(dir, 0o700) == nil {
		_ = os.WriteFile(marker, []byte(current+"\n"), 0o600)
	}
}

// bannerInfo is the technical text beside the mark: this CLI's version, the server and the
// version it last reported (from the local cache, never a network call), and the working folder.
func bannerInfo(prog, serverURL string) []string {
	info := []string{"Levelrail CLI " + localVersionInfo().Version}
	server := serverURL
	if u, err := url.Parse(serverURL); err == nil && u.Host != "" {
		server = u.Host
	}
	if dir, err := configDir(prog); err == nil {
		if v := cliupdate.ServerVersionFor(dir, strings.TrimRight(serverURL, "/")); v != "" {
			server += "  server " + v
		}
	}
	info = append(info, server)
	if wd, err := os.Getwd(); err == nil {
		info = append(info, shortPath(wd, 30))
	}
	return info
}

// shortPath writes a folder with ~ for the home directory and the middle elided when long.
func shortPath(p string, limit int) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		p = "~" + strings.TrimPrefix(p, home)
	}
	if len([]rune(p)) <= limit {
		return p
	}
	return filepath.Join("~", "…", filepath.Base(filepath.Dir(p)), filepath.Base(p))
}

func envSet(lookupEnv func(string) (string, bool), key string) bool {
	v, ok := lookupEnv(key)
	return ok && v != "" && v != "0"
}

// notSignedInFix is the 401 message for a request sent with no token, naming the exact fix.
func notSignedInFix(prog, profile, apiURL string) string {
	const thisMacProfile = "this-mac"
	msg := fmt.Sprintf("not signed in: no saved login for profile %q", profile)
	// Hint only: the profile in use is never switched, and this-mac is for this machine's server.
	if other := savedProfileForURL(prog, apiURL, profile, ""); other != "" && other != thisMacProfile {
		return msg + " (a login for this server is saved, add --profile " + other + ")"
	}
	if u, err := url.Parse(apiURL); err == nil && profile != thisMacProfile && isLoopbackName(u.Hostname()) {
		if c, err := readCredentialsFile(prog, thisMacProfile); err == nil && c.Token != "" {
			msg += " (a this-mac login exists, add --profile " + thisMacProfile + ")"
		}
	}
	return msg
}

// signInFixArgv is the login command as argv, for JSON errors an agent can hand to a person or a runner.
func signInFixArgv(prog, profile, apiURL string) []string {
	return append([]string{prog, "login"}, firstRunLoginArgs(apiURL, profile)...)
}

// isLoopbackURL reports whether rawURL points at this machine, where password login over plain http is fine.
func isLoopbackURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// firstRunLoginArgs passes the address as the login argument, so it is checked to be a Levelrail server first, and picks the login flow a server can actually complete: the session cookie is Secure, so plain http off-host needs the device flow.
func firstRunLoginArgs(apiURL, profile string) []string {
	args := []string{apiURL, "--profile", profile}
	if strings.HasPrefix(apiURL, "http://") && !isLoopbackURL(apiURL) {
		args = append(args, "--device")
	}
	return args
}

// knownServerURL is the address from the environment, a saved profile, a repo pointer or this machine's server record, "" when only the built-in default is left.
func knownServerURL(prog, profile string, lookupEnv func(string) (string, bool)) string {
	if u := localServerFor("", prog, profile, lookupEnv); u != "" {
		return u
	}
	if apiclient.ResolveAPIURLOrigin("", lookupEnv, prog, profile).Origin == apiclient.OriginDefault {
		return ""
	}
	return resolveAPIURL("", lookupEnv, prog, profile)
}

func printServerURLPrompt(w io.Writer, def string) {
	if def == "" {
		_, _ = fmt.Fprint(w, "Server URL (for example https://deploy.example.com): ")
		return
	}
	_, _ = fmt.Fprintf(w, "Server URL [%s]: ", def)
}

// offerFirstRunLogin asks an interactive user with no saved login for a server URL and signs in, returning the new URL and token.
func offerFirstRunLogin(prog, profile, apiURL string, lookupEnv func(string) (string, bool), in io.Reader, stdout, stderr io.Writer) (newURL, token string, ok bool) {
	reader := bufio.NewReader(in)
	_, _ = fmt.Fprintf(stderr, "No saved login for profile %q. Sign in now? [Y/n] ", profile)
	answer, _ := reader.ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(answer)); a == "n" || a == "no" {
		return "", "", false
	}
	// The built-in default is not offered unless something on record points there.
	if apiURL == defaultAPIURL && knownServerURL(prog, profile, lookupEnv) == "" {
		apiURL = ""
	}
	printServerURLPrompt(stderr, apiURL)
	line, _ := reader.ReadString('\n')
	if u := strings.TrimSpace(line); u != "" {
		n, err := normalizeServerURL(u)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return "", "", false
		}
		apiURL = n
	}
	if apiURL == "" {
		_, _ = fmt.Fprintf(stderr, "No server URL. next: %s login https://your-server\n", prog)
		return "", "", false
	}
	if code := runAuthLogin(prog, firstRunLoginArgs(apiURL, profile), stdout, stderr, lookupEnv, in); code != exitOK {
		return "", "", false
	}
	creds, err := readCredentialsFile(prog, profile)
	if err != nil || creds.Token == "" {
		return "", "", false
	}
	return apiURL, creds.Token, true
}

// firstRunInteractive is true only with a real terminal on stdin and stderr, so scripts never prompt.
var firstRunInteractive = func() bool {
	return !ciMode && isTerminal(os.Stdin) && isTerminal(os.Stderr)
}
