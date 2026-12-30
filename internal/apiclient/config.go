package apiclient

import (
	"bufio"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// DefaultAPIURL is a zero-config local default, so a caller with no
// flag, env var, or credentials file still reaches a locally running
// control plane out of the box: its own defaultHTTPAddr
// (cmd/levelrail/main.go) is ":8080", so this is that same port on
// loopback.
const DefaultAPIURL = "http://localhost:8080"

// EnvAPIToken, EnvAPIURL, and EnvProfile are this project's established
// APP_*-env-var-prefix convention (see internal/brand's own envPrefix,
// and cmd/levelrail/main.go's APP_DATA_DIR/APP_HTTP_ADDR/etc.), not a
// product-name-specific prefix: renaming the product later must not
// require renaming these. Every caller of this package (the CLI, the
// MCP server) uses these same names, so a token or URL set for one is
// already set for the other.
const (
	EnvAPIToken = "APP_API_TOKEN" //nolint:gosec // this is the name of an env var, not a credential value
	EnvAPIURL   = "APP_API_URL"
	EnvProfile  = "APP_PROFILE"
)

// CredentialsFileName is the file ReadCredentialsFile reads, inside a
// directory named after the caller's own binary (ConfigDir below), not
// a hardcoded product name.
const CredentialsFileName = "credentials"

// DefaultProfile is the section ResolveProfile falls back to when
// neither a --profile flag nor APP_PROFILE is set, and the section an
// old, pre-profile flat credentials file (no "[section]" headers at
// all) is read as, for backward compatibility with every credentials
// file written before profile support existed.
const DefaultProfile = "default"

// ResolveProfile picks the active profile name by precedence:
// flagProfile, then EnvProfile, then DefaultProfile. It never returns
// an empty string.
func ResolveProfile(flagProfile string, lookupEnv func(string) (string, bool)) string {
	name, _ := ResolveProfileSource(flagProfile, lookupEnv)
	return name
}

// Profile name sources, in precedence order, reported by ResolveProfileSource.
const (
	SourceFlag    = "flag"
	SourceEnv     = "env"
	SourceRepo    = "repo pointer"
	SourceDefault = "default"
)

// ResolveProfileSource is ResolveProfile plus where the name came from:
// flag, then env, then the repo pointer file, then the default profile.
func ResolveProfileSource(flagProfile string, lookupEnv func(string) (string, bool)) (name, source string) {
	if flagProfile != "" {
		return flagProfile, SourceFlag
	}
	if v, ok := lookupEnv(EnvProfile); ok && v != "" {
		return v, SourceEnv
	}
	if p, ok := FindRepoPointerFromCwd(); ok && p.Profile != "" {
		return p.Profile, SourceRepo
	}
	return DefaultProfile, SourceDefault
}

// ResolveToken picks an API token by precedence: flagToken, then
// EnvAPIToken, then profile's section of the local credentials file.
// Returns "" (not an error) if none is set: an empty token is a valid,
// if unlikely to succeed, thing to send, and letting the server's own
// 401 be what reports "not authenticated" keeps this function from
// duplicating that judgment.
func ResolveToken(flagToken string, lookupEnv func(string) (string, bool), prog, profile string) string {
	creds, credsErr := ReadCredentialsFile(prog, profile)
	explicit := flagToken
	if explicit == "" {
		if v, ok := lookupEnv(EnvAPIToken); ok {
			explicit = v
		}
	}
	if explicit != "" {
		if credsErr == nil && creds.InstanceID != "" {
			registerTokenPin(explicit, tokenPin{pin: creds.pin(), prog: prog, profile: profile})
		}
		return explicit
	}
	if credsErr == nil && creds.Token != "" {
		registerTokenPin(creds.Token, tokenPin{pin: creds.pin(), enforce: true, prog: prog, profile: profile})
		return creds.Token
	}
	return ""
}

func (c Credentials) pin() ServerPin {
	return ServerPin{InstanceID: c.InstanceID, Fingerprint: c.Fingerprint, Name: c.ServerName, APIURL: c.APIURL}
}

// ResolveAPIURL picks the base API URL by precedence: flagURL, then
// EnvAPIURL, then a repo pointer address a saved profile uses, then
// profile's section of the credentials file, then DefaultAPIURL.
func ResolveAPIURL(flagURL string, lookupEnv func(string) (string, bool), prog, profile string) string {
	// Never a pointer-only address, so a caller that ignores the origin still sends nothing there.
	return ResolveAPIURLOrigin(flagURL, lookupEnv, prog, profile).URL
}

// Credentials is ReadCredentialsFile/WriteCredentialsFile's in-memory
// shape: the same two values as EnvAPIURL/EnvAPIToken.
type Credentials struct {
	APIURL string
	Token  string
	// InstanceID, Fingerprint and ServerName pin the server the token was issued by.
	InstanceID  string
	Fingerprint string
	ServerName  string
	// TrustedDevice is the server-issued device cookie value that lets a repeat
	// login from this machine skip new-device approval. A secret, kept 0600.
	TrustedDevice string
	// TokenExpiresAt is the token's expiry (RFC3339) as reported at login, so
	// expiry warnings need no network call.
	TokenExpiresAt string
	// TokenID is the server's id of a token this machine issued, so only that one is revoked later.
	TokenID string
	// LocalDevDataDir marks a token of a "dev" instance: it binds the token to that instance.
	LocalDevDataDir string
	// TLSFingerprint pins an internal or self signed server certificate.
	TLSFingerprint string
	// TLSRoot is the server's own CA root (base64 DER), used instead of TLSFingerprint once known.
	TLSRoot string
	// SSHTunnel marks a sign-in reached through "connect --ssh": it is sent only while this user's
	// ssh holds the loopback port. Empty for every other sign-in.
	SSHTunnel string
}

// Credentials file keys for the server pin. Not env vars: the file is the only reader.
const (
	keyInstanceID  = "APP_INSTANCE_ID"
	keyFingerprint = "APP_SERVER_FINGERPRINT"
	keyServerName  = "APP_SERVER_NAME"
	keyTrustedDev  = "APP_TRUSTED_DEVICE"
	keyTokenExpiry = "APP_TOKEN_EXPIRES_AT" //nolint:gosec // a file key name, not a credential
	keyTokenID     = "APP_TOKEN_ID"         //nolint:gosec // a file key name, not a credential
	keyLocalDevDir = "APP_LOCAL_DEV_DATA_DIR"
	keyTLSRoot     = "APP_TLS_ROOT"
	keySSHTunnel   = "APP_SSH_TUNNEL"
)

// ConfigDir is "~/.config/<prog>", prog being the caller's own binary
// basename (filepath.Base(os.Args[0])), never a hardcoded product name:
// this makes the credentials file location follow the binary
// automatically if it's ever renamed, the same rebrandability property
// required everywhere else in this codebase.
func ConfigDir(prog string) (string, error) {
	if prog == "" {
		prog = "cli"
	}
	// The short name is the same binary, so it shares the canonical config and credentials.
	if prog == "lrail" {
		prog = "levelrail-cli"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".config", prog), nil
}

// ProfileSummary is ListProfiles' element type: a profile's name and API
// URL, deliberately never its token. See ListProfiles.
type ProfileSummary struct {
	Name   string
	APIURL string
}

// parsedCredentialsFile is ReadCredentialsFile/WriteCredentialsFile's
// shared parse result: every section keyed by name, plus the order
// sections first appeared in the file, so WriteCredentialsFile can
// round-trip an existing file's other profiles untouched and
// ListProfiles can report profiles in a stable, file order.
type parsedCredentialsFile struct {
	sections map[string]Credentials
	order    []string
}

// parseCredentialsFile reads path as INI-style sections ("[name]"
// headers, "KEY=VALUE" lines under each), matching ~/.aws/credentials'
// own format. A file with no "[section]" header at all (every
// credentials file written before profile support existed) is read
// entirely as DefaultProfile, so an old flat file still loads correctly.
func parseCredentialsFile(path string) (parsedCredentialsFile, error) {
	f, err := os.Open(path) //nolint:gosec // fixed, caller-controlled config path derived from the binary's own name, not request input
	if err != nil {
		return parsedCredentialsFile{}, err
	}
	defer func() { _ = f.Close() }()

	parsed := parsedCredentialsFile{sections: map[string]Credentials{}}
	section := DefaultProfile
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if name, ok := sectionHeaderName(line); ok {
			section = name
			parsed.ensureSection(section)
			continue
		}
		parsed.setKeyValueLine(section, line)
	}
	if err := scanner.Err(); err != nil {
		return parsedCredentialsFile{}, fmt.Errorf("read credentials file %s: %w", path, err)
	}
	return parsed, nil
}

// sectionHeaderName reports whether line is an INI "[name]" section
// header, and if so, its name (DefaultProfile for an empty "[]").
func sectionHeaderName(line string) (string, bool) {
	if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") {
		return "", false
	}
	name := strings.TrimSpace(line[1 : len(line)-1])
	if name == "" {
		name = DefaultProfile
	}
	return name, true
}

// ensureSection registers section in p's sections/order the first time
// it's seen, so an empty section (or one with no recognized key) still
// shows up in ListProfiles.
func (p *parsedCredentialsFile) ensureSection(section string) {
	if _, ok := p.sections[section]; !ok {
		p.sections[section] = Credentials{}
		p.order = append(p.order, section)
	}
}

// setKeyValueLine parses a "KEY=VALUE" line into section's Credentials,
// ignoring any key it doesn't recognize (forward-compatible with a
// future key added to the file) and any line with no "=" at all.
func (p *parsedCredentialsFile) setKeyValueLine(section, line string) {
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return
	}
	key, value = strings.TrimSpace(key), strings.TrimSpace(value)

	p.ensureSection(section)
	creds := p.sections[section]
	// The server chose its identity values and they are printed, also those saved before they were checked.
	switch key {
	case EnvAPIURL:
		creds.APIURL = value
	case EnvAPIToken:
		creds.Token = value
	case keyInstanceID:
		creds.InstanceID = printable(value)
	case keyFingerprint:
		creds.Fingerprint = printable(value)
	case keyServerName:
		creds.ServerName = printable(value)
	case keyTrustedDev:
		creds.TrustedDevice = value
	case keyTokenExpiry:
		creds.TokenExpiresAt = value
	case keyTokenID:
		creds.TokenID = value
	case keyLocalDevDir:
		creds.LocalDevDataDir = value
	case EnvTLSFingerprint:
		creds.TLSFingerprint = value
	case keyTLSRoot:
		creds.TLSRoot = value
	case keySSHTunnel:
		creds.SSHTunnel = value
	}
	p.sections[section] = creds
}

// ReadCredentialsFile reads profile's section from prog's credentials
// file. A missing file is a plain error the caller treats as "no
// credentials file," not logged or reported: this is the
// lowest-priority source in ResolveToken/ResolveAPIURL's precedence
// chain, its absence is the common case, not a problem. A file that
// exists but has no section named profile returns a zero Credentials
// and no error, the same "nothing configured here" shape, since asking
// for an unconfigured profile is not itself a failure to read the file.
func ReadCredentialsFile(prog, profile string) (Credentials, error) {
	dir, err := ConfigDir(prog)
	if err != nil {
		return Credentials{}, err
	}
	path := filepath.Join(dir, CredentialsFileName)

	parsed, err := parseCredentialsFile(path)
	if err != nil {
		return Credentials{}, err
	}
	creds := parsed.sections[profile]
	registerTLSPin(creds.APIURL, creds.TLSFingerprint)
	registerTLSRoot(creds.APIURL, creds.TLSRoot)
	// A dev token stays bound to its instance after its profile is renamed.
	if profile == LocalProfile || creds.LocalDevDataDir != "" {
		registerLocalToken(creds)
	}
	// The name is checked too, for profiles saved before the mark existed.
	if creds.SSHTunnel != "" || (strings.HasPrefix(profile, SSHProfilePrefix) && isLoopbackURL(creds.APIURL)) {
		registerSSHToken(creds)
	}
	return creds, nil
}

// ListProfiles returns every profile section configured in prog's
// credentials file, in the order they first appear, each with its API
// URL but never its token: see ProfileSummary. Returns a nil slice, no
// error, for a missing file, the same "nothing configured" shape
// ReadCredentialsFile's own doc comment describes.
func ListProfiles(prog string) ([]ProfileSummary, error) {
	dir, err := ConfigDir(prog)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, CredentialsFileName)

	parsed, err := parseCredentialsFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	summaries := make([]ProfileSummary, 0, len(parsed.order))
	for _, name := range parsed.order {
		summaries = append(summaries, ProfileSummary{Name: name, APIURL: parsed.sections[name].APIURL})
	}
	return summaries, nil
}

// checkOneLine refuses a value that would spill into another line, and so another profile, of the file.
func (c Credentials) checkOneLine(profile string) error {
	for _, kv := range [][2]string{{"profile name", profile}, {EnvAPIURL, c.APIURL}, {EnvAPIToken, c.Token}, {keyInstanceID, c.InstanceID}, {keyFingerprint, c.Fingerprint}, {keyServerName, c.ServerName}, {keyTrustedDev, c.TrustedDevice}, {keyTokenExpiry, c.TokenExpiresAt}, {keyTokenID, c.TokenID}, {keyLocalDevDir, c.LocalDevDataDir}, {EnvTLSFingerprint, c.TLSFingerprint}, {keyTLSRoot, c.TLSRoot}, {keySSHTunnel, c.SSHTunnel}} {
		if strings.ContainsAny(kv[1], "\r\n") {
			return fmt.Errorf("credentials not saved: %s has a line break", kv[0])
		}
	}
	return nil
}

// WriteCredentialsFile writes creds under profile's section in prog's
// credentials file, creating ConfigDir(prog) if it doesn't exist yet,
// and leaving every other profile section already in the file
// untouched. "auth login" is this function's only caller today: it is
// the one command that produces a credential rather than just consuming
// one. 0o600 on both the directory and the file, tighter than
// ReadCredentialsFile's own comment on the file needing to stay
// hand-editable: a freshly minted API token is a live credential, not a
// value that should ever be group- or world-readable by default.
// protect limits the file to this user where a mode cannot, before the token is written to it.
func WriteCredentialsFile(prog, profile string, creds Credentials, protect func(path string) error) error {
	if err := creds.checkOneLine(profile); err != nil {
		return err
	}
	dir, err := ConfigDir(prog)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory %s: %w", dir, err)
	}
	path := filepath.Join(dir, CredentialsFileName)

	parsed, err := parseCredentialsFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read existing credentials file %s: %w", path, err)
	}
	if parsed.sections == nil {
		parsed.sections = map[string]Credentials{}
	}
	if _, seen := parsed.sections[profile]; !seen {
		parsed.order = append(parsed.order, profile)
	}
	// A later login by another flow must not forget this machine's trusted-device id.
	// Only carried over for the same server: a device cookie belongs to the instance that issued it.
	if prev := parsed.sections[profile]; creds.TrustedDevice == "" && prev.InstanceID == creds.InstanceID {
		creds.TrustedDevice = prev.TrustedDevice
	}
	// A login made under a pin keeps it for the next run.
	if creds.TLSFingerprint == "" && creds.TLSRoot == "" {
		creds.TLSFingerprint, creds.TLSRoot = savedTLSPin(creds.APIURL)
	}
	parsed.sections[profile] = creds

	var sb strings.Builder
	sb.WriteString("# written by \"" + prog + " auth login\"\n")
	for _, name := range parsed.order {
		c := parsed.sections[name]
		sb.WriteString("[" + name + "]\n")
		if c.APIURL != "" {
			sb.WriteString(EnvAPIURL + "=" + c.APIURL + "\n")
		}
		if c.Token != "" {
			sb.WriteString(EnvAPIToken + "=" + c.Token + "\n")
		}
		for _, kv := range [][2]string{{keyInstanceID, c.InstanceID}, {keyFingerprint, c.Fingerprint}, {keyServerName, c.ServerName}, {keyTrustedDev, c.TrustedDevice}, {keyTokenExpiry, c.TokenExpiresAt}, {keyTokenID, c.TokenID}, {keyLocalDevDir, c.LocalDevDataDir}, {EnvTLSFingerprint, c.TLSFingerprint}, {keyTLSRoot, c.TLSRoot}, {keySSHTunnel, c.SSHTunnel}} {
			if kv[1] != "" {
				sb.WriteString(kv[0] + "=" + kv[1] + "\n")
			}
		}
		sb.WriteString("\n")
	}

	// Temp file plus rename so a crash never leaves a half-written credentials file.
	tmp, err := os.CreateTemp(dir, ".credentials-*")
	if err != nil {
		return fmt.Errorf("write credentials file %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write credentials file %s: %w", path, err)
	}
	// The rename below keeps these permissions.
	if err := protect(tmp.Name()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write credentials file %s: %w", path, err)
	}
	if _, err := tmp.WriteString(sb.String()); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write credentials file %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write credentials file %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("write credentials file %s: %w", path, err)
	}
	return nil
}

// EnvInsecureHTTP lets a caller knowingly send credentials over plain http to a non-loopback host.
const EnvInsecureHTTP = "APP_INSECURE_HTTP"

var insecureHTTPFlag atomic.Bool

// SetInsecureHTTP records the --insecure-http flag for every client in this process.
func SetInsecureHTTP(allow bool) { insecureHTTPFlag.Store(allow) }

func envTruthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func loopbackAddr(host string) bool {
	if isLoopbackHost(host) {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// CheckCleartextHTTP refuses an http:// target on a non-loopback host, so a password or token
// never crosses the network unencrypted unless the caller opted in by flag or EnvInsecureHTTP.
func CheckCleartextHTTP(rawURL string, allow bool, lookupEnv func(string) (string, bool)) error {
	u, err := url.Parse(rawURL)
	if err != nil || !strings.EqualFold(u.Scheme, "http") || loopbackAddr(u.Hostname()) {
		return nil
	}
	if allow || insecureHTTPFlag.Load() {
		return nil
	}
	if v, ok := lookupEnv(EnvInsecureHTTP); ok && envTruthy(v) {
		return nil
	}
	return fmt.Errorf("refusing to send credentials over plain http to %s: use an https:// URL, or pass --insecure-http (or set %s=1) if you accept that risk. If this host has a public https address, try https://%s (same host, no port). --insecure-http is only for a private network you trust", u.Host, EnvInsecureHTTP, u.Hostname())
}
