package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// loginAbilities is every ability a default login token may carry; root is only ever asked for explicitly.
var loginAbilities = []string{"read", "read:sensitive", "write", "write:sensitive", "deploy"}

// envLoginUsername picks the password flow at a terminal, like --username.
const envLoginUsername = "APP_LOGIN_USERNAME"

// loginAtTerminal is true when a person can approve a sign-in in a browser.
var loginAtTerminal = func(stdin io.Reader) bool {
	return stdin == io.Reader(os.Stdin) && firstRunInteractive()
}

// cappedLoginAbilities is what the account holds, never including root.
func cappedLoginAbilities(held []string) []string {
	if slices.Contains(held, "root") {
		return slices.Clone(loginAbilities)
	}
	return slices.Clone(held)
}

// Plain http to a non-loopback host is refused before any credential is sent, unless --insecure-http or the env override is set.
func runAuthLogin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, usernameP, passwordP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := sessionFlagSet(prog, "auth login", "print the new token resource as JSON to stdout and nothing else", stderr)
	var tokenName, abilitiesFlag, clientNameFlag string
	var expiresInDays int
	var deviceFlag, reauthFlag, waitFlag, printToken, forceFlag, insecureHTTP, withToken bool
	var codeFlag string
	var openFlag triBool
	var approvalTimeout time.Duration
	fs.BoolVar(&insecureHTTP, "insecure-http", false, "allow sending credentials over plain http to a non-loopback host (default: refused; "+apiclient.EnvInsecureHTTP+"=1 does the same)")
	fs.StringVar(&codeFlag, "code", "", "pairing code from the dashboard's \"Connect CLI\" button (XXXX-XXXX); signs in with no password and no approval")
	fs.Var(&openFlag, "open", "open the approval page in a browser when a new device needs approval (default: on at a desktop terminal, off over SSH and in scripts)")
	fs.BoolVar(&waitFlag, "wait", false, "wait for new-device approval even when not at a terminal (default: fail at once with the fix)")
	fs.DurationVar(&approvalTimeout, "approval-timeout", 0, "how long to wait for new-device approval (default: "+envLoginApprovalTimeout+" env var, then 3m)")
	fs.BoolVar(&withToken, "with-token", false, "read an existing API token from the first line of stdin and save it (no token on argv)")
	fs.BoolVar(&withToken, "token-stdin", false, "same as --with-token")
	fs.BoolVar(&reauthFlag, "reauth", false, "replace the server this profile is pinned to (use after the server was reinstalled or restored)")
	fs.BoolVar(&forceFlag, "force", false, "sign in again even when a valid saved login exists (default: reuse it and make no new session)")
	fs.StringVar(&tokenName, "token-name", "", "name for the newly minted token (default: \"levelrail-cli-<timestamp>\")")
	fs.StringVar(&abilitiesFlag, "abilities", "", "comma-separated ability list for the new token (default: everything your account holds except root)")
	fs.IntVar(&expiresInDays, "expires-in-days", 0, "token lifetime in days (default: 90)")
	fs.BoolVar(&deviceFlag, "device", false, "log in via the device code flow (print a code, approve it from the web dashboard) instead of username/password")
	fs.StringVar(&clientNameFlag, "client-name", "", "optional label for the device request shown in the approval UI, --device only (default: local hostname)")
	fs.BoolVar(&printToken, "print-token", false, "print the new token value to stdout (default: only save it to the credentials file)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, authLoginUsage(prog)) }

	var positional []string
	for rest := args; ; {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return exitOK
			}
			return exitUsage
		}
		if fs.NArg() == 0 {
			break
		}
		positional = append(positional, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	jsonOut := *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	of := outputFlags{format, *queryFlagP}

	if insecureHTTP {
		apiclient.SetInsecureHTTP(true)
	}
	typedURL, err := typedServerURL(positional, *apiURLFlagP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if typedURL != "" {
		*apiURLFlagP = typedURL
	}
	addressTyped := *apiURLFlagP != ""
	if !withToken {
		*apiURLFlagP = preferLocalServer(*apiURLFlagP, prog, resolveProfile(*profileFlagP, lookupEnv), lookupEnv, stderr)
	}
	// A password, device cookie or minted token only goes to an address the user saved or typed.
	if m, bad := savedLoginMismatch(*apiURLFlagP, lookupEnv, prog, resolveProfile(*profileFlagP, lookupEnv)); bad {
		return reportError(stdout, stderr, jsonOut, m)
	}

	// With no address anywhere, ask or fail: localhost is never assumed.
	if *apiURLFlagP == "" && knownServerURL(prog, resolveProfile(*profileFlagP, lookupEnv), lookupEnv) == "" {
		// --with-token reads the token from stdin, so it cannot also prompt.
		canAsk := !withToken && (stdin != io.Reader(os.Stdin) || firstRunInteractive())
		u, err := askServerURL(prog, canAsk, stdin, stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		*apiURLFlagP, typedURL, addressTyped = u, u, true
	}
	loginURL := resolveAPIURL(*apiURLFlagP, lookupEnv, prog, resolveProfile(*profileFlagP, lookupEnv))
	if err := apiclient.CheckCleartextHTTP(loginURL, insecureHTTP, lookupEnv); err != nil {
		return reportError(stdout, stderr, jsonOut, cleartextRefusal(prog, loginURL, resolveProfile(*profileFlagP, lookupEnv), err))
	}

	if *usernameP == "" {
		if v, ok := lookupEnv(envLoginUsername); ok {
			*usernameP = v
		}
	}
	// A person at a terminal approves in the browser unless a flag asks for another flow.
	viaBrowser := !withToken && !deviceFlag && codeFlag == "" && *usernameP == "" && *passwordP == "" &&
		abilitiesFlag == "" && tokenName == "" && expiresInDays == 0 && !jsonOut && *outputFlagP == "" && loginAtTerminal(stdin)
	profileNamed := profileIsNamed(prog, *profileFlagP, lookupEnv)
	// A typed address must identify itself before any credential is asked for or sent.
	if typedURL != "" {
		info, err := checkIsLevelrail(prog, typedURL)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if viaBrowser && !profileNamed {
			*profileFlagP = hostProfileName(prog, typedURL, *info, lookupEnv)
		}
	}

	// A token from the environment was not issued for an address typed here, so it is not tried there.
	envToken, _ := lookupEnv(envAPIToken)
	if !withToken && !forceFlag && !reauthFlag && (!addressTyped || envToken == "") {
		if st, ok := reusableLogin(prog, *profileFlagP, *apiURLFlagP, lookupEnv); ok {
			if viaBrowser && !profileNamed {
				saved, _ := readCredentialsFile(prog, st.Profile)
				defer offerProfileDefault(prog, st.Profile, &instanceInfo{InstanceID: saved.InstanceID}, stderr)
			}
			return reportReused(st, stdout, stderr, of)
		}
	}

	if withToken {
		return runAuthLoginWithToken(prog, *apiURLFlagP, *profileFlagP, stdin, stdout, stderr, lookupEnv, of, jsonOut, reauthFlag)
	}

	// These sign-ins have no session to end the replaced token with, so that token ends itself.
	endReplaced := func(code int) int { return code }
	if forceFlag || reauthFlag {
		profile := resolveProfile(*profileFlagP, lookupEnv)
		old, _ := readCredentialsFile(prog, profile)
		endReplaced = func(code int) int {
			if code == exitOK {
				endReplacedToken(prog, profile, old, lookupEnv, stderr)
			}
			return code
		}
	}

	if deviceFlag {
		// Full access never includes root, so it is asked for by name.
		access := ""
		if abilitiesFlag == "root" {
			access = "root"
		}
		return endReplaced(runDeviceLogin(prog, *apiURLFlagP, *profileFlagP, clientNameFlag, access, reauthFlag, printToken, stdout, stderr, lookupEnv, of, jsonOut, deviceLoginOptions{openMode: openFlag.val}))
	}

	if codeFlag != "" {
		return endReplaced(runAuthLoginCode(prog, *apiURLFlagP, *profileFlagP, codeFlag, clientNameFlag, reauthFlag, stdout, stderr, lookupEnv, of, jsonOut))
	}

	if viaBrowser {
		_, _ = fmt.Fprintf(stderr, "Signing in through your browser (for a password sign-in: %s login --username NAME).\n", prog)
		return endReplaced(runDeviceLogin(prog, *apiURLFlagP, *profileFlagP, clientNameFlag, "", reauthFlag, printToken, stdout, stderr, lookupEnv, of, jsonOut, deviceLoginOptions{openMode: openFlag.val, interactive: true, takeover: !profileNamed}))
	}

	abilities := splitAndTrim(abilitiesFlag)
	if expiresInDays < 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--expires-in-days must not be negative"))
	}
	if tokenName == "" {
		tokenName = "levelrail-cli-" + time.Now().UTC().Format("20060102-150405")
	}

	ctx := withApprovalOptions(context.Background(), approvalOptions{timeout: approvalTimeout, open: openFlag.val, wait: waitFlag})
	sf := sessionFlags{*usernameP, *passwordP, *apiURLFlagP, *profileFlagP}
	profile := resolveProfile(sf.profileFlag, lookupEnv)
	apiURL := resolveAPIURL(sf.apiURLFlag, lookupEnv, prog, profile)
	if err := requireHumanForLogin(prog, profile, apiURL, sf, stdin); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	serverInfo, err := checkLoginServer(prog, profile, apiURL, reauthFlag, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	var old replacedLogin
	var haveOld bool
	if forceFlag || reauthFlag {
		old, haveOld = savedLoginToReplace(prog, profile, apiURL, lookupEnv)
	}
	sessionClient, loginResp, err := loggedInSessionClient(ctx, sf, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if len(abilities) == 0 {
		held, err := sessionClient.MyAbilities(ctx)
		if err != nil {
			_ = sessionClient.Logout(ctx)
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read your abilities (or pass --abilities): %w", err))
		}
		if abilities = cappedLoginAbilities(held); len(abilities) == 0 {
			_ = sessionClient.Logout(ctx)
			return reportError(stdout, stderr, jsonOut, newValidationError("this account holds no abilities, so no token can be made for it; ask an administrator"))
		}
	}

	created, err := sessionClient.CreateToken(ctx, createTokenRequest{Name: tokenName, Abilities: abilities, ExpiresInDays: expiresInDays})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("mint API token: %w", err))
	}

	if err := writeCredentialsFile(prog, profile, withServerPin(credentials{APIURL: apiURL, Token: created.Token, TrustedDevice: sessionClient.trustedDevice(), TokenExpiresAt: expiryString(created.ExpiresAt)}, serverInfo)); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("save credentials: %w", err))
	}
	defer offerProfileDefault(prog, profile, serverInfo, stderr)
	if haveOld {
		revokeReplaced(ctx, sessionClient, old, created.ID)
	}
	// The token carries on its own; ending the login session keeps the server's session list to real browsers.
	_ = sessionClient.Logout(ctx)

	// The token is already saved; keeping it off stdout stops it leaking into logs and scrollback.
	shown := created
	if !printToken {
		shown.Token = ""
	}
	if err := renderResult(stdout, of.Format, of.Query, shown, func() {
		dir, _ := configDir(prog)
		_, _ = fmt.Fprintf(stdout, "logged in as %q\n", loginResp.Username)
		printDashboardAddress(stdout, apiURL, created.Token)
		_, _ = fmt.Fprintf(stdout, "token %q (id %s) created and saved to %s/%s under profile %q\n", created.Name, created.ID, dir, credentialsFileName, profile)
		if printToken {
			_, _ = fmt.Fprintf(stdout, "token value (shown once, not recoverable again): %s\n", created.Token)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// typedServerURL is the address given on this command line as <url> or --api-url, "" when neither.
// A bare --api-url returns "" too, keeping its lenient check for older servers and scripts.
func typedServerURL(positional []string, flagURL string) (string, error) {
	if len(positional) == 0 {
		return "", nil
	}
	if len(positional) > 1 {
		return "", newValidationError("login takes one server URL, got %d arguments", len(positional))
	}
	u, err := normalizeServerURL(positional[0])
	if err != nil {
		return "", err
	}
	if flagURL != "" && strings.TrimRight(flagURL, "/") != u {
		return "", newValidationError("give the server URL once: %q and --api-url %q differ", positional[0], flagURL)
	}
	return u, nil
}

// normalizeServerURL gives a bare host https and drops a trailing slash.
func normalizeServerURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "", newValidationError("that is not a server URL, use a form like https://deploy.example.com")
	}
	return strings.TrimRight(s, "/"), nil
}

// askServerURL prompts for the address, or fails with the command to run when nobody can answer.
func askServerURL(prog string, canAsk bool, stdin io.Reader, stderr io.Writer) (string, error) {
	missing := newValidationError("no server URL. next: %s login https://your-server", prog)
	if !canAsk {
		return "", missing
	}
	_, _ = fmt.Fprint(stderr, "Server URL (for example https://deploy.example.com): ")
	// Unbuffered so the username and password prompts still see their input.
	line := strings.TrimSpace(readLineUnbuffered(stdin))
	if line == "" {
		return "", missing
	}
	return normalizeServerURL(line)
}

// checkIsLevelrail refuses an address that does not answer with a Levelrail server identity.
func checkIsLevelrail(prog, apiURL string) (*instanceInfo, error) {
	info, err := apiclient.FetchInstanceInfo(context.Background(), nil, apiURL)
	if err != nil {
		return nil, fmt.Errorf("cannot reach a Levelrail server at %s: %w", apiURL, err)
	}
	if info == nil {
		return nil, newValidationError("%s does not answer as a Levelrail server, check the address. For a server too old to identify itself: %s login --api-url %s", apiURL, prog, apiURL)
	}
	return info, nil
}

// cleartextRefusal keeps the refusal and adds commands that work: https, or the explicit opt-in.
func cleartextRefusal(prog, apiURL, profile string, refusal error) error {
	u, err := url.Parse(apiURL)
	if err != nil {
		return newValidationError("%s", refusal.Error())
	}
	host, suffix := u.Hostname(), ""
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if profile != defaultProfile {
		suffix = " --profile " + profile
	}
	return withGuidance(newValidationError("%s", refusal.Error()), "",
		fmt.Sprintf("%s login https://%s%s", prog, host, suffix),
		// --device because a password session cookie is not sent back over plain http.
		fmt.Sprintf("%s login %s --insecure-http --device%s   # only on a private network you trust", prog, apiURL, suffix))
}

// reportReused tells the caller an existing login was kept, so nothing new was created on the server.
func reportReused(st sessionStatus, stdout, stderr io.Writer, of outputFlags) int {
	if err := renderResult(stdout, of.Format, of.Query, st, func() {
		_, _ = fmt.Fprintf(stdout, "already signed in as %q on profile %q (%s), reusing the saved login: no new session, no approval needed. Pass --force to sign in again.\n", st.Identity, st.Profile, st.APIURL)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// requireHumanForLogin refuses to prompt when nobody is at the terminal, naming the command a person runs instead.
func requireHumanForLogin(prog, profile, apiURL string, sf sessionFlags, stdin io.Reader) error {
	if stdin != io.Reader(os.Stdin) || stdinIsTerminal() || (sf.username != "" && sf.password != "") {
		return nil
	}
	return newValidationError("no valid credential for profile %q and this is not a terminal, so no login can be started here. A person must run: %s. Or paste a one-time code from the dashboard's \"Connect CLI\" button: %s login --api-url %s --profile %s --code XXXX-XXXX. State as JSON: %s whoami --json",
		profile, loginFix(prog, profile, apiURL), prog, apiURL, profile, prog)
}

// expiryString is the RFC3339 form credentials store, empty when the token never expires.
func expiryString(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// splitAndTrim turns "read, write" into []string{"read", "write"}:
// comma-separated, trimming whitespace around each entry, dropping any
// empty ones (a trailing comma, doubled comma).
func splitAndTrim(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func authLoginUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s login <url> [flags]
  %[1]s auth login <url> [flags]

The URL is the address of your server; a bare host name gets https. With no
URL and no saved server, a terminal asks for it first. The address is checked
to be a Levelrail server before any credential is asked for.

If this profile already holds a login the server accepts, nothing happens:
the saved login is reused (no new session, no new-device approval). --force
signs in again. With no terminal and no valid login it fails at once and
names the command a person must run.

At a terminal, login opens your browser to approve the sign-in, gets a token
with full access (your account's, without root; the approver can lower it)
and makes that profile the default,
unless --profile, APP_PROFILE or the repo names the profile. When the default
profile belongs to another server, the profile is named after the host. Pass --username (or set APP_LOGIN_USERNAME) for a password sign-in.

Without a terminal, or with --username, it
authenticates with a username and password (prompted interactively,
without echo for the password, when not given as flags), then mints a
real API token from that session and saves it to this CLI's own
credentials file. Every later command's --token/%[2]s/credentials-file
resolution then finds it automatically.

Plain-http targets work on loopback (127.0.0.1, localhost, ::1). For any
other host use an https URL; plain http to another host is refused for every
sign-in method, including --device and --code, unless --insecure-http (or the
APP_INSECURE_HTTP env var) is set on a private network you trust. The new token is saved to the credentials file and is not
printed unless you pass --print-token.

With --code XXXX-XXXX: signs in with a short-lived, single-use pairing code
copied from the dashboard's "Connect CLI" button. No password, no new
device approval. The code is issued only to a signed-in dashboard session.

When a password sign-in comes from a new device, the CLI prints the
dashboard page to approve it on and the two-digit number to type, opens that
page when a desktop browser is available (--open / --open=false), and waits
up to --approval-timeout (default 3m). Outside a terminal it fails at once
with the fix unless --wait is given.

With --device: prints a short code and a URL, waits for an operator to
approve it from the web dashboard's CLI Access page, then saves the
resulting token the same way. --username/
--password/--token-name/--expires-in-days are ignored in this mode. The
token gets the approver's abilities without root, and the approver can lower
it. --abilities root asks for root; the server grants it only with
APP_DEVICE_TOKEN_ALLOW_ROOT=true and a root approver. The printed link
uses the address this CLI actually reached, with the code pre-filled.

On the server itself no --api-url is needed: without a saved address, the
address the running server recorded is used (run it as the same user or
as root).

Flags:
  --username string          admin username (prompted if omitted)
  --password string          admin password (prompted without echo if omitted)
  --api-url string             control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string             named credentials profile to save this login under (overrides APP_PROFILE, default "default"); lets one operator manage multiple control planes without overwriting each other's credentials
  --token-name string         name for the new token (default: "levelrail-cli-<timestamp>")
  --abilities string           comma-separated ability list (default: what your account holds, never root unless named here)
  --expires-in-days int      token lifetime in days (default: 90)
  --print-token                print the new token value to stdout (default: saved only)
  --insecure-http            allow plain http to a non-loopback host (default: refused)
  --force                         sign in again even when a valid saved login exists and end its token (default: reuse it, no new session)
  --reauth                       replace the server this profile is pinned to (after the server was reinstalled or restored)
  --with-token                read an existing API token from the first line of stdin and save it after the server accepts it (alias --token-stdin); example: %[1]s login --with-token < token.txt
  --code string                pairing code from the dashboard's "Connect CLI" button
  --open                         open the approval page in a browser (default: on at a desktop terminal)
  --wait                          wait for new-device approval when not at a terminal
  --approval-timeout duration  how long to wait for new-device approval (default 3m)
  --device                       log in via the device code flow instead of username/password
  --client-name string       optional label for the device request shown in the approval UI, --device only (default: local hostname)
  --json                          print the new token resource as JSON to stdout; with --device, the first stdout line is a JSON object with the approval URL, code and expiry
  --output string                output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string                 JMESPath expression to filter the result before printing
  -h, --help                    show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
