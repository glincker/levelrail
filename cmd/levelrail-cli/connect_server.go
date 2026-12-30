package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/tlspin"
)

const connectUsage = `Usage:
  %[1]s connect <url> [flags]
  %[1]s connect --ssh <[user@]host> [flags]   tunnel over your own ssh, then sign in; runs until Control C

Connects this computer to a server: shows its fingerprints, asks you to compare them with
"Connect another computer" in the dashboard, then opens device sign-in. An internal
certificate is trusted only by the fingerprint you confirm. After sign-in the server's own CA
is pinned for this address, so a renewed certificate keeps working.

Flags:
  --ssh string               reach a server that only has ssh open (dashboard port: APP_CONNECT_SSH_REMOTE_PORT, 8080)
  --access string            what to ask for: read (default), deploy or full
  --profile string           credentials profile to save under (overrides APP_PROFILE, default "default")
  --tls-fingerprint string   SHA-256 of the certificate shown in the dashboard, required without a terminal
  --client-name string       label shown on the approval page (default: this computer's name)
  --yes                      accept the server identity without asking (never accepts an untrusted certificate)
  --reauth                   replace the server this profile is pinned to
  --json                     print the sign-in result as JSON (prompts stay on stderr)
  -h, --help                 show this help
`

var connectAccess = map[string]string{"read": "read", "deploy": "deploy", "full": ""}

type connectOptions struct {
	url, profile, access, fingerprint, clientName string
	yes, reauth, interactive, jsonOut             bool
}

func runConnectServer(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	// ref: 2a12bb6f5ce3
	var o connectOptions
	var sshHost string
	fs := flag.NewFlagSet(prog+" connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, connectUsage, prog) }
	fs.StringVar(&sshHost, "ssh", "", "")
	fs.StringVar(&o.access, "access", "read", "")
	fs.StringVar(&o.profile, "profile", "", "")
	fs.StringVar(&o.fingerprint, "tls-fingerprint", "", "")
	fs.StringVar(&o.clientName, "client-name", "", "")
	fs.BoolVar(&o.yes, "yes", false, "")
	fs.BoolVar(&o.reauth, "reauth", false, "")
	fs.BoolVar(&o.jsonOut, "json", false, "")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		o.url, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if o.url == "" && fs.NArg() == 1 {
		o.url = fs.Arg(0)
	} else if fs.NArg() > 0 {
		fs.Usage()
		return exitUsage
	}
	access, ok := connectAccess[o.access]
	if sshHost != "" && ok && o.url == "" {
		return runConnectSSH(prog, sshHost, o, access, stdout, stderr, lookupEnv, stdin)
	}
	if o.url == "" || !ok {
		fs.Usage()
		return exitUsage
	}
	apiURL, err := connectURL(o.url)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitUsage
	}
	o.url, o.profile = apiURL, resolveProfile(o.profile, lookupEnv)
	o.interactive = stdinIsTerminal()
	if err := apiclient.CheckCleartextHTTP(apiURL, false, lookupEnv); err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	printLANHint(context.Background(), stderr, apiURL, lookupEnv)
	if err := confirmConnection(prog, o, bufio.NewReader(stdin), stderr); err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	format, err := resolveOutputFormat(o.jsonOut, "")
	if err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	code := runAuthLoginDevice(prog, apiURL, o.profile, o.clientName, access, o.reauth, false, stdout, stderr, lookupEnv, outputFlags{Format: format}, o.jsonOut)
	if code == exitOK {
		pinInternalRoot(prog, o.profile, stderr)
	}
	return code
}

// pinInternalRoot swaps the profile's confirmed certificate for the CA that signed it. Without one the
// certificate stays pinned, and the person is told that a renewal ends the connection.
func pinInternalRoot(prog, profile string, stderr io.Writer) {
	creds, err := readCredentialsFile(prog, profile)
	if err != nil || creds.TLSFingerprint == "" {
		return
	}
	if creds, err = apiclient.PinInternalRoot(context.Background(), creds); err == nil {
		err = writeCredentialsFile(prog, profile, creds)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Only the current certificate is trusted (%s). When it is renewed, connect again with the fingerprint from the dashboard, or use a public certificate.\n", err)
	}
}

// connectURL accepts a bare host as https and drops any trailing slash.
func connectURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" {
		return "", fmt.Errorf("%q is not a server URL", raw)
	}
	return raw, nil
}

// confirmConnection checks the certificate and the server identity before any sign-in,
// registering the certificate pin when this computer does not trust the certificate.
func confirmConnection(prog string, o connectOptions, in *bufio.Reader, stderr io.Writer) error {
	saved, _ := readCredentialsFile(prog, o.profile)
	if strings.HasPrefix(o.url, "https://") {
		cert, err := apiclient.ProbeCertificate(context.Background(), o.url, savedFor(o.url, saved).TLSRoot)
		if err != nil {
			return err
		}
		pin, err := choosePin(prog, o, saved, cert, in, stderr)
		if err != nil {
			return err
		}
		if pin != "" {
			apiclient.RegisterTLSPin(o.url, pin)
		}
	}
	info, err := apiclient.FetchInstanceInfo(context.Background(), nil, o.url)
	if err != nil {
		return err
	}
	if info == nil {
		return fmt.Errorf("%s did not report a server identity; check the URL, or update the server", o.url)
	}
	_, _ = fmt.Fprintf(stderr, "Server: %s\n", describeServer(*info))
	if o.yes || (saved.InstanceID == info.InstanceID && saved.Fingerprint == info.Fingerprint) {
		return nil
	}
	if !o.interactive {
		return errors.New("compare the fingerprint above with the dashboard, then re-run with --yes")
	}
	return askMatch(in, stderr, "Does this match the server fingerprint in the dashboard?")
}

// savedFor is the saved profile when it belongs to url, else an empty one.
func savedFor(url string, saved credentials) credentials {
	if strings.TrimRight(saved.APIURL, "/") != url {
		return credentials{}
	}
	return saved
}

// choosePin returns the certificate fingerprint to pin, or "" when normal verification
// applies. A changed or unexpected certificate is never re-pinned without being named.
func choosePin(prog string, o connectOptions, saved credentials, cert *apiclient.ServerCertificate, in *bufio.Reader, stderr io.Writer) (string, error) {
	want := tlspin.Normalize(o.fingerprint)
	if !tlspin.Valid(want) {
		return "", errors.New("--tls-fingerprint must be a SHA-256 fingerprint")
	}
	if want != "" {
		if want != cert.Fingerprint {
			return "", fmt.Errorf("certificate mismatch: %s presented another certificate than the one you gave. Read the fingerprint in the dashboard again, it changes when the certificate is renewed; if it is the same, check the URL, DNS and any proxy", o.url)
		}
		return want, nil
	}
	saved = savedFor(o.url, saved)
	pinned := tlspin.Normalize(saved.TLSFingerprint)
	switch {
	case saved.TLSRoot != "" && cert.RootTrusted:
		return "", nil // reading the profile registered the root
	case pinned != "" && pinned == cert.Fingerprint:
		return pinned, nil
	case saved.TLSRoot != "" || pinned != "":
		// The new value is left out on purpose: it has to come from the dashboard, not from this connection.
		return "", fmt.Errorf("certificate changed: %s does not present what profile %q trusts. Open \"Connect another computer\" in the dashboard and run \"%s connect %s --profile %s --tls-fingerprint <value shown there>\"",
			o.url, o.profile, prog, o.url, o.profile)
	}
	if cert.PublicTrusted {
		return "", nil
	}
	_, _ = fmt.Fprintf(stderr, "This computer does not trust the certificate at %s.\nSHA-256: %s\nExpires: %s\n",
		o.url, cert.Fingerprint, cert.NotAfter.Format("2006-01-02 15:04 MST"))
	if !o.interactive {
		return "", errors.New("not a terminal: compare it with the dashboard and pass --tls-fingerprint")
	}
	if err := askMatch(in, stderr, "Does this match the certificate fingerprint in the dashboard?"); err != nil {
		return "", err
	}
	return cert.Fingerprint, nil
}

func askMatch(in *bufio.Reader, stderr io.Writer, question string) error {
	_, _ = fmt.Fprintf(stderr, "%s [y/N] ", question)
	line, _ := typedLine(in)
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errors.New("not confirmed, nothing was sent to the server")
	}
	return nil
}
