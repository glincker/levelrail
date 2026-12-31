package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// stringMapFlag is a flag.Value for a repeatable "KEY=VALUE" flag (e.g.
// --build-arg), accumulating into a map. Registered via fs.Var: the
// stdlib flag package has no native repeated-string-flag support.
type stringMapFlag map[string]string

func (m stringMapFlag) String() string {
	if len(m) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(m))
	for k, v := range m {
		pairs = append(pairs, k+"="+v)
	}
	return strings.Join(pairs, ",")
}

// Set splits s on the first "=" and records it. Called once per
// occurrence of the flag on the command line.
func (m stringMapFlag) Set(s string) error {
	key, value, ok := strings.Cut(s, "=")
	if !ok || key == "" {
		return fmt.Errorf("invalid KEY=VALUE %q, want a key, an \"=\", and a value", s)
	}
	m[key] = value
	return nil
}

// Value is a path#field reference into Vault, never a secret value itself.
type vaultEnvFlag map[string]appVaultEnvRef

func (m vaultEnvFlag) String() string {
	if len(m) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(m))
	for k, v := range m {
		pairs = append(pairs, k+"="+v.Path+"#"+v.Key)
	}
	return strings.Join(pairs, ",")
}

// Splits on the last '#' so a Vault KV path containing '#' stays intact.
func (m vaultEnvFlag) Set(s string) error {
	key, ref, ok := strings.Cut(s, "=")
	if !ok || key == "" {
		return fmt.Errorf("invalid KEY=path#field %q, want a key, an \"=\", and a path#field value", s)
	}
	sep := strings.LastIndex(ref, "#")
	if sep < 0 {
		return fmt.Errorf("invalid vault reference %q, want \"path#field\"", ref)
	}
	path, field := ref[:sep], ref[sep+1:]
	if path == "" || field == "" {
		return fmt.Errorf("invalid vault reference %q, want \"path#field\"", ref)
	}
	m[key] = appVaultEnvRef{Path: path, Key: field}
	return nil
}

// Ordered list, not a map: an egress allowlist is a sequence of entries.
type egressAllowFlag []appEgressAllow

func (f *egressAllowFlag) String() string {
	if f == nil || len(*f) == 0 {
		return ""
	}
	parts := make([]string, len(*f))
	for i, a := range *f {
		parts[i] = a.Host + ":" + egressPortSpec(a)
	}
	return strings.Join(parts, ",")
}

// Splits on the last ':' so hosts never need IPv6 special-casing, matching the egress.allow schema.
func (f *egressAllowFlag) Set(s string) error {
	sep := strings.LastIndex(s, ":")
	if sep < 0 {
		return fmt.Errorf("invalid host:port %q, want a host, a \":\", and a port", s)
	}
	host, portStr := s[:sep], s[sep+1:]
	if host == "" {
		return fmt.Errorf("invalid host:port %q, host must not be empty", s)
	}
	port, portEnd, err := parseEgressPortSpec(portStr)
	if err != nil {
		return fmt.Errorf("invalid host:port %q, %w", s, err)
	}
	*f = append(*f, appEgressAllow{Host: host, Port: port, PortEnd: portEnd})
	return nil
}

// Syntax only; the server also enforces the widest allowed range.
func parseEgressPortSpec(s string) (port, portEnd int, err error) {
	lo, hi, isRange := strings.Cut(s, "-")
	if port, err = strconv.Atoi(lo); err != nil || port < 1 || port > 65535 {
		return 0, 0, fmt.Errorf("port must be a number between 1 and 65535, or a range like 8000-8100")
	}
	if isRange {
		if portEnd, err = strconv.Atoi(hi); err != nil || portEnd < port || portEnd > 65535 {
			return 0, 0, fmt.Errorf("port range end must be between the start port and 65535")
		}
	}
	return port, portEnd, nil
}

func egressPortSpec(a appEgressAllow) string {
	if a.PortEnd > a.Port {
		return strconv.Itoa(a.Port) + "-" + strconv.Itoa(a.PortEnd)
	}
	return strconv.Itoa(a.Port)
}

// parseQuietOnError keeps the full usage for -h only. For a bad flag the flag
// package prints its error line and then calls Usage, which buries the error
// under a screen of help, so Usage is swapped for a one-line pointer.
func parseQuietOnError(fs *flag.FlagSet, args []string, stderr io.Writer) error {
	orig := fs.Usage
	fs.Usage = func() {}
	err := fs.Parse(args)
	fs.Usage = orig
	switch {
	case err == nil:
	case errors.Is(err, flag.ErrHelp):
		if orig != nil {
			orig()
		} else {
			fs.PrintDefaults()
		}
	default:
		_, _ = fmt.Fprintf(stderr, "run \"%s --help\" for the flags this command accepts\n", fs.Name())
	}
	return err
}

// --json stays as shorthand for --output json so existing scripts keep working.
func apiFlagSet(prog, cmdLabel, jsonUsage string, stderr io.Writer) (fs *flag.FlagSet, tokenFlag, apiURLFlag, profileFlag *string, jsonOut *bool, outputFlag, queryFlag *string) {
	fs = flag.NewFlagSet(prog+" "+cmdLabel, flag.ContinueOnError)
	fs.SetOutput(stderr)
	tokenFlag = fs.String("token", "", "API token (overrides "+apiTokenEnvHelp+" and the credentials file)")
	apiURLFlag = fs.String("api-url", "", "control plane API base URL (overrides "+apiURLEnvHelp+" and the credentials file, default "+defaultAPIURL+")")
	profileFlag = fs.String("profile", "", "named credentials profile to read (overrides "+envProfile+", default \""+defaultProfile+"\")")
	jsonOut = fs.Bool("json", false, jsonUsage)
	outputFlag, queryFlag = bindOutputQueryFlags(fs)
	return fs, tokenFlag, apiURLFlag, profileFlag, jsonOut, outputFlag, queryFlag
}

// Split out so hand-built FlagSets can share the output flags without duplicating descriptions.
func bindOutputQueryFlags(fs *flag.FlagSet) (outputFlag, queryFlag *string) {
	outputFlag = fs.String("output", "", "output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)")
	queryFlag = fs.String("query", "", "JMESPath expression to filter the result before printing (e.g. \"[?status=='running'].name\")")
	return outputFlag, queryFlag
}

func apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag string, lookupEnv func(string) (string, bool)) *Client {
	profile := resolveProfile(profileFlag, lookupEnv)
	applyScope(prog, profile, lookupEnv)
	target := apiclient.ResolveAPIURLOrigin(apiURLFlag, lookupEnv, prog, profile)
	token := resolveToken(tokenFlag, lookupEnv, prog, profile)
	credURL, err := target.ForCredentials(token, prog)
	if err != nil {
		var m apiclient.PointerMismatch
		if errors.As(err, &m) && token == "" && m.Reason == "" && firstRunInteractive() {
			if u, t, ok := confirmPointerLogin(prog, profile, m, lookupEnv, os.Stdin, os.Stdout, os.Stderr); ok {
				return NewClient(u, t, apiclient.WithRejectedCredentialFix(nextStepLine(prog, profile, u)))
			}
		}
		return NewClient(target.URL, "", apiclient.WithTransport(apiclient.RefusingTransport(err)))
	}
	apiURL := credURL.String()
	if token != "" {
		noteExpiry(prog, profile, token, lookupEnv, os.Stderr)
	}
	if token == "" {
		// Nothing to send yet, so on the server itself name the server that really runs here.
		if u := localServerFor(apiURLFlag, prog, profile, lookupEnv); u != "" {
			apiURL = u
		}
	}
	if token == "" && firstRunInteractive() {
		if u, t, ok := offerFirstRunLogin(prog, profile, apiURL, lookupEnv, os.Stdin, os.Stdout, os.Stderr); ok {
			apiURL, token = u, t
		}
	}
	if token == "" {
		pendingSignInFix = signInFixArgv(prog, profile, apiURL)
		return NewClient(apiURL, token, apiclient.WithNoCredentialsFix(notSignedInFix(prog, profile, apiURL)))
	}
	return NewClient(apiURL, token, apiclient.WithRejectedCredentialFix(nextStepLine(prog, profile, apiURL)), serverBanner(apiURL, profile), tokenExpiryNotice(prog, profile, os.Stderr))
}

// Bundled to keep parameter counts under golangci-lint's limit.
type credentialFlags struct {
	Token, APIURL, Profile string
}

// apiClientFromCredentialFlags is apiClientFromFlags taking cf as one
// value instead of three separate strings.
func apiClientFromCredentialFlags(prog string, cf credentialFlags, lookupEnv func(string) (string, bool)) *Client {
	return apiClientFromFlags(prog, cf.APIURL, cf.Token, cf.Profile, lookupEnv)
}

// Session-auth counterpart of apiFlagSet; these commands never accept bearer tokens.
func sessionFlagSet(prog, cmdLabel, jsonUsage string, stderr io.Writer) (fs *flag.FlagSet, username, password, apiURLFlag, profileFlag *string, jsonOut *bool, outputFlag, queryFlag *string) {
	fs = flag.NewFlagSet(prog+" "+cmdLabel, flag.ContinueOnError)
	fs.SetOutput(stderr)
	username = fs.String("username", "", "admin username (prompted if omitted)")
	password = fs.String("password", "", "admin password (prompted without echo if omitted)")
	apiURLFlag = fs.String("api-url", "", "control plane API base URL (overrides "+apiURLEnvHelp+" and the credentials file, default "+defaultAPIURL+")")
	profileFlag = fs.String("profile", "", "named credentials profile to read (overrides "+envProfile+", default \""+defaultProfile+"\")")
	jsonOut = fs.Bool("json", false, jsonUsage)
	outputFlag, queryFlag = bindOutputQueryFlags(fs)
	return fs, username, password, apiURLFlag, profileFlag, jsonOut, outputFlag, queryFlag
}

// sessionFlags bundles sessionFlagSet's resolved --username/--password/
// --api-url/--profile flag values, keeping loggedInSessionClient under
// golangci-lint's parameter-count limit.
type sessionFlags struct {
	username, password, apiURLFlag, profileFlag string
}

// Returns the login response too, since callers like auth login print the username from it.
func loggedInSessionClient(ctx context.Context, sf sessionFlags, prog string, lookupEnv func(string) (string, bool), stdin io.Reader, stderr io.Writer) (*authSessionClient, loginResponse, error) {
	readPassword := func() (string, error) {
		b, err := readHidden(int(os.Stdin.Fd()))
		return string(b), err
	}
	resolvedUsername, resolvedPassword, err := resolveLoginCredentials(sf.username, sf.password, stdin, stderr, readPassword)
	if err != nil {
		return nil, loginResponse{}, err
	}

	profile := resolveProfile(sf.profileFlag, lookupEnv)
	sessionClient, err := newAuthSessionClient(resolveAPIURL(sf.apiURLFlag, lookupEnv, prog, profile))
	if err != nil {
		return nil, loginResponse{}, err
	}

	if saved, rerr := readCredentialsFile(prog, profile); rerr == nil && savedDeviceMatchesServer(saved, sessionClient.baseURL) {
		sessionClient.seedTrustedDevice(saved.TrustedDevice)
	}
	loginResp, err := sessionClient.Login(ctx, resolvedUsername, resolvedPassword)
	done := "the password was accepted"
	if err == nil && loginResp.ApprovalRequired {
		done = "approved"
		loginResp, err = sessionClient.awaitApproval(ctx, prog, loginResp, lookupEnv, stderr)
	}
	if err == nil && loginResp.MFARequired {
		loginResp, err = sessionClient.finishTwoFactor(ctx, prog, done, loginResp.MFAToken, stdin, stderr)
		if loginResp.Username == "" {
			loginResp.Username = resolvedUsername
		}
	}
	if err != nil {
		return nil, loginResponse{}, fmt.Errorf("log in as %q: %w", resolvedUsername, err)
	}
	if loginResp.PasswordChangeRequired {
		// This session can only change the password, which the dashboard does. Ending it is best effort.
		_ = sessionClient.Logout(ctx)
		return nil, loginResponse{}, newValidationError("%q has a temporary password, so no command can use it yet. next: open %s/login, sign in and set a new password, then run this again", resolvedUsername, sessionClient.baseURL)
	}
	return sessionClient, loginResp, nil
}

func requireArgs(fs *flag.FlagSet, stderr io.Writer, prog, cmdLabel, argsLabel string, n int) ([]string, bool) {
	rest := fs.Args()
	if n == 1 {
		rest = fillName(fs, stderr, prog, cmdLabel, argsLabel, rest)
	}
	if len(rest) != n {
		_, _ = fmt.Fprintf(stderr, "%s: %s requires %s\n\n", prog, cmdLabel, argsLabel)
		fs.Usage()
		return nil, false
	}
	return rest, true
}

// requireOneArg extracts fs's single required positional argument,
// labeled argLabel in the usage error a subcommand like "channels
// delete <id>" or "apps log-drain get <name>" prints when it's missing.
func requireOneArg(fs *flag.FlagSet, stderr io.Writer, prog, cmdLabel, argLabel string) (string, bool) {
	if wantsAppArg(argLabel) && fs.NArg() == 0 {
		if name, _ := linkedAppName(); name != "" {
			return name, true
		}
	}
	rest, ok := requireArgs(fs, stderr, prog, cmdLabel, "exactly one "+argLabel, 1)
	if !ok {
		return "", false
	}
	return rest[0], true
}

// Pointers are read only after fs.Parse succeeds.
type apiFlagPtrs struct {
	token, apiURL, profile *string
	jsonOut                *bool
	output, query          *string
}

// Format already folds in the legacy --json flag, see resolveOutputFormat.
type outputFlags struct {
	Format outputFormat
	Query  string
}

// ok is false when parsing, --help, or a bad --output already wrote to stderr; return exitCode unchanged.
func parseAPIFlags(fs *flag.FlagSet, args []string, flags apiFlagPtrs, prog string, stderr io.Writer) (tokenFlag, apiURLFlag, profileFlag string, jsonOut bool, of outputFlags, exitCode int, ok bool) {
	args, jsonFields := extractJSONFields(fs, args)
	args, dryRunRequested = extractDryRun(fs, args)
	if err := parseQuietOnError(fs, reorderArgsFlagsFirst(fs, args), stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return "", "", "", false, outputFlags{}, exitOK, false
		}
		return "", "", "", false, outputFlags{}, exitUsage, false
	}
	format, ferr := resolveOutputFormat(*flags.jsonOut, *flags.output)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return "", "", "", false, outputFlags{}, exitValidation, false
	}
	query := *flags.query
	if jsonFields != "" && query == "" {
		query = fieldsQueryPrefix + jsonFields
		format = outputJSON
	}
	structuredOutput = *flags.jsonOut || jsonFields != "" || format == outputJSON || format == outputNDJSON || format == outputYAML
	if err := resolveAllRefFlags(prog, fs, structuredOutput, stderr); err != nil {
		return "", "", "", false, outputFlags{}, reportError(os.Stdout, stderr, structuredOutput, err), false
	}
	// --output json must report errors as JSON exactly like --json does.
	return *flags.token, *flags.apiURL, *flags.profile, *flags.jsonOut || jsonFields != "" || format == outputJSON, outputFlags{format, query}, 0, true
}

// dryRunRequested is set by the shared --dry-run flag and read when the API client is built.
var dryRunRequested bool

// extractDryRun registers --dry-run once for every verb built on parseAPIFlags. A verb
// that declares its own --dry-run keeps its own meaning, so the flag is left in args.
func extractDryRun(fs *flag.FlagSet, args []string) ([]string, bool) {
	if fs.Lookup("dry-run") != nil {
		return args, false
	}
	out := make([]string, 0, len(args))
	on := false
	for _, a := range args {
		if a == "--dry-run" || a == "-dry-run" {
			on = true
			continue
		}
		out = append(out, a)
	}
	return out, on
}

// extractJSONFields turns "--json name,status" or "--json=name" into a field list and
// leaves a bare --json alone. The space form needs a comma so "--json myapp" stays an argument.
func extractJSONFields(fs *flag.FlagSet, args []string) ([]string, string) {
	if fs.Lookup("json") == nil {
		return args, ""
	}
	fields := ""
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(out, args[i:]...), fields
		case strings.HasPrefix(a, "--json=") && jsonFieldListRE.MatchString(strings.TrimPrefix(a, "--json=")):
			fields = strings.TrimPrefix(a, "--json=")
		case (a == "--json" || a == "-json") && i+1 < len(args) && strings.Contains(args[i+1], ",") && jsonFieldListRE.MatchString(args[i+1]):
			fields = args[i+1]
			i++
		default:
			out = append(out, a)
			continue
		}
		out = append(out, "--json")
	}
	return out, fields
}

var jsonFieldListRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(,[A-Za-z_][A-Za-z0-9_]*)*$`)

// Same contract as parseAPIFlags: ok false means the caller returns exitCode unchanged.
func parseSessionFlags(fs *flag.FlagSet, args []string, jsonOutP *bool, outputFlagP, queryFlagP *string, prog string, stderr io.Writer) (jsonOut bool, of outputFlags, exitCode int, ok bool) {
	if err := parseQuietOnError(fs, reorderArgsFlagsFirst(fs, args), stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, outputFlags{}, exitOK, false
		}
		return false, outputFlags{}, exitUsage, false
	}
	jsonOut = *jsonOutP
	format, ferr := resolveOutputFormat(jsonOut, *outputFlagP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return false, outputFlags{}, exitValidation, false
	}
	return jsonOut, outputFlags{format, *queryFlagP}, 0, true
}

// ok is false once the login failure has been reported; return exitCode unchanged.
func buildSessionClient(ctx context.Context, sf sessionFlags, prog string, lookupEnv func(string) (string, bool), stdin io.Reader, stdout, stderr io.Writer, jsonOut bool) (client *authSessionClient, exitCode int, ok bool) {
	sessionClient, _, err := loggedInSessionClient(ctx, sf, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return nil, reportError(stdout, stderr, jsonOut, err), false
	}
	return sessionClient, 0, true
}

type sessionFlagPtrs struct {
	username, password, apiURL, profile *string
	jsonOut                             *bool
	output, query                       *string
}

type singleArgCmd struct {
	prog, cmdLabel, argLabel string
}

// ok is false once parsing or the missing-arg check has reported; return exitCode unchanged.
func parseSingleArgClient(fs *flag.FlagSet, args []string, flags apiFlagPtrs, stderr io.Writer, cmd singleArgCmd, lookupEnv func(string) (string, bool)) (client *Client, name string, jsonOut bool, of outputFlags, exitCode int, ok bool) {
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, flags, cmd.prog, stderr)
	if !ok {
		return nil, "", false, outputFlags{}, exitCode, false
	}

	name, ok = requireOneArg(fs, stderr, cmd.prog, cmd.cmdLabel, cmd.argLabel)
	if !ok {
		return nil, "", false, outputFlags{}, exitUsage, false
	}

	return apiClientFromFlags(cmd.prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), name, jsonOut, of, exitOK, true
}

type twoArgCmd struct {
	prog, cmdLabel, argsLabel string
}

// Same ok contract as parseSingleArgClient.
func parseTwoArgClient(fs *flag.FlagSet, args []string, flags apiFlagPtrs, stderr io.Writer, cmd twoArgCmd, lookupEnv func(string) (string, bool)) (client *Client, first, second string, jsonOut bool, of outputFlags, exitCode int, ok bool) {
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, flags, cmd.prog, stderr)
	if !ok {
		return nil, "", "", false, outputFlags{}, exitCode, false
	}

	positional, ok := requireArgs(fs, stderr, cmd.prog, cmd.cmdLabel, cmd.argsLabel, 2)
	if !ok {
		return nil, "", "", false, outputFlags{}, exitUsage, false
	}

	return apiClientFromFlags(cmd.prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), positional[0], positional[1], jsonOut, of, exitOK, true
}

// Same ok contract as parseSingleArgClient.
func parseListClient(fs *flag.FlagSet, args []string, flags apiFlagPtrs, prog string, stderr io.Writer, lookupEnv func(string) (string, bool)) (client *Client, jsonOut bool, of outputFlags, exitCode int, ok bool) {
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, flags, prog, stderr)
	if !ok {
		return nil, false, outputFlags{}, exitCode, false
	}
	return apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), jsonOut, of, exitOK, true
}

// flag.FlagSet stops parsing at the first positional, so 'apps get web --json' would silently ignore --json.
// fs must define all flags first, so boolean flags can be told apart from value flags.
// This is why the rewrite is needed at all.
func reorderArgsFlagsFirst(fs *flag.FlagSet, args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if len(a) == 0 || a[0] != '-' || a == "-" {
			positional = append(positional, a)
			continue
		}

		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			// "--flag=value" already carries its value in this one
			// token, nothing more to consume.
			continue
		}
		fl := fs.Lookup(name)
		if fl == nil {
			// Unknown flag: leave it to fs.Parse to report the real
			// error rather than guessing whether it takes a value.
			continue
		}
		if bv, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && bv.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positional...)
}

// savedDeviceMatchesServer is true only when the server at apiURL is the one the saved device cookie was issued for.
func savedDeviceMatchesServer(saved credentials, apiURL string) bool {
	if saved.TrustedDevice == "" || saved.InstanceID == "" {
		return false
	}
	info, err := apiclient.FetchInstanceInfo(context.Background(), nil, apiURL)
	return err == nil && info != nil && info.InstanceID == saved.InstanceID && info.Fingerprint == saved.Fingerprint
}

// confirmPointerLogin sends a password to a pointer-only address only after the person at the terminal types yes.
func confirmPointerLogin(prog, profile string, m apiclient.PointerMismatch, lookupEnv func(string) (string, bool), in io.Reader, stdout, stderr io.Writer) (apiURL, token string, ok bool) {
	_, _ = fmt.Fprintf(stderr, "No saved login for profile %q. The repo pointer %s names %s, which no saved profile uses.\nSign in there? Type yes to confirm, or rerun with --api-url: ", profile, m.Path, m.PointerURL)
	if strings.ToLower(readLineUnbuffered(in)) != "yes" {
		_, _ = fmt.Fprintln(stderr, m.Error())
		return "", "", false
	}
	if code := runAuthLogin(prog, firstRunLoginArgs(m.PointerURL, profile), stdout, stderr, lookupEnv, in); code != exitOK {
		return "", "", false
	}
	creds, err := readCredentialsFile(prog, profile)
	if err != nil || creds.Token == "" {
		return "", "", false
	}
	return m.PointerURL, creds.Token, true
}

// readLineUnbuffered reads one line a byte at a time, so the login prompts after it still see their input.
func readLineUnbuffered(in io.Reader) string {
	var sb strings.Builder
	b := make([]byte, 1)
	for {
		n, err := in.Read(b)
		if n == 1 && b[0] != '\n' {
			sb.WriteByte(b[0])
		}
		if err != nil || (n == 1 && b[0] == '\n') {
			return strings.TrimSpace(sb.String())
		}
	}
}

func registerAllProfiles(fs *flag.FlagSet) *bool {
	return fs.Bool("all-profiles", false, "run against every saved profile and tag each row with its profile (a failing profile is reported, the rest still run)")
}

type profileResult struct {
	Profile string
	Data    any
	Err     error
}

// perProfileEnv hides token and URL env vars so one profile's credentials never reach another server.
func perProfileEnv(next func(string) (string, bool)) func(string) (string, bool) {
	return func(key string) (string, bool) {
		switch key {
		case envAPIToken, envLevelrailToken, envAPIURL, envLevelrailAPIURL, envProfile:
			return "", false
		}
		return next(key)
	}
}

// runAcrossProfiles builds one client per saved profile and tolerates per-profile failure.
func runAcrossProfiles(prog string, lookupEnv func(string) (string, bool), fn func(c *Client) (any, error)) ([]profileResult, error) {
	names, err := savedProfileNames(prog)
	if err != nil {
		return nil, fmt.Errorf("list profiles: %w", err)
	}
	if len(names) == 0 {
		return nil, newValidationError("no saved profiles, run \"%s auth login\" first", prog)
	}
	env := perProfileEnv(lookupEnv)
	results := make([]profileResult, 0, len(names))
	for _, name := range names {
		res := profileResult{Profile: name}
		if resolveToken("", env, prog, name) == "" {
			res.Err = fmt.Errorf("not signed in, run \"%s auth login --profile %s\"", prog, name)
		} else {
			res.Data, res.Err = fn(apiClientFromFlags(prog, "", "", name, env))
		}
		results = append(results, res)
	}
	return results, nil
}

// profileTaggedRows flattens results into JSON rows that each carry a "profile" field.
func profileTaggedRows(results []profileResult) []map[string]any {
	rows := []map[string]any{}
	for _, r := range results {
		if r.Err != nil || r.Data == nil {
			continue
		}
		raw, err := json.Marshal(r.Data)
		if err != nil {
			continue
		}
		var list []map[string]any
		if json.Unmarshal(raw, &list) != nil {
			var one map[string]any
			if json.Unmarshal(raw, &one) != nil {
				continue
			}
			list = []map[string]any{one}
		}
		for _, row := range list {
			row["profile"] = r.Profile
			rows = append(rows, row)
		}
	}
	return rows
}

// renderAcrossProfiles prints tagged JSON rows, or one titled section per profile for tables.
// The exit code is non-zero when any profile failed.
func renderAcrossProfiles(stdout, stderr io.Writer, of outputFlags, results []profileResult, printOne func(data any)) int {
	var firstErr error
	for _, r := range results {
		if r.Err != nil {
			_, _ = fmt.Fprintf(stderr, "profile %s: %v\n", r.Profile, r.Err)
			if firstErr == nil {
				firstErr = r.Err
			}
		}
	}
	rows := profileTaggedRows(results)
	if err := renderResult(stdout, of.Format, of.Query, rows, func() {
		for _, r := range results {
			if r.Err != nil {
				continue
			}
			_, _ = fmt.Fprintf(stdout, "== profile %s ==\n", r.Profile)
			printOne(r.Data)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if firstErr != nil {
		return exitCodeForError(firstErr)
	}
	return exitOK
}
