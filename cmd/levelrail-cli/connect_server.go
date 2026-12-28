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

Connects this computer to a server: shows its fingerprints, asks you to compare them with
"Connect another computer" in the dashboard, then opens device sign-in. An internal
certificate is trusted only by the fingerprint you confirm.

Flags:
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
	fs := flag.NewFlagSet(prog+" connect", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, connectUsage, prog) }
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
	if err := confirmConnection(prog, o, bufio.NewReader(stdin), stderr); err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	format, err := resolveOutputFormat(o.jsonOut, "")
	if err != nil {
		return reportError(stdout, stderr, o.jsonOut, err)
	}
	return runAuthLoginDevice(prog, apiURL, o.profile, o.clientName, access, o.reauth, false, stdout, stderr, lookupEnv, outputFlags{Format: format}, o.jsonOut)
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
		cert, err := apiclient.ProbeCertificate(context.Background(), o.url)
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

// choosePin returns the certificate fingerprint to pin, or "" when normal verification
// applies. A changed or unexpected certificate is never re-pinned without being named.
func choosePin(prog string, o connectOptions, saved credentials, cert *apiclient.ServerCertificate, in *bufio.Reader, stderr io.Writer) (string, error) {
	want := tlspin.Normalize(o.fingerprint)
	if !tlspin.Valid(want) {
		return "", errors.New("--tls-fingerprint must be a SHA-256 fingerprint")
	}
	if want != "" {
		if want != cert.Fingerprint {
			return "", fmt.Errorf("certificate mismatch: %s presented %s, not the fingerprint you gave. Do not sign in until the dashboard shows this value; check the URL, DNS and any proxy", o.url, cert.Fingerprint)
		}
		return want, nil
	}
	pinned := ""
	if apiURL := strings.TrimRight(saved.APIURL, "/"); apiURL == o.url {
		pinned = tlspin.Normalize(saved.TLSFingerprint)
	}
	if pinned != "" {
		if pinned == cert.Fingerprint {
			return pinned, nil
		}
		return "", fmt.Errorf("certificate changed: profile %q pinned %s but %s now presents %s. If the dashboard shows the new value, run \"%s connect %s --profile %s --tls-fingerprint %s\"",
			o.profile, pinned, o.url, cert.Fingerprint, prog, o.url, o.profile, cert.Fingerprint)
	}
	if cert.PublicTrusted {
		return "", nil
	}
	_, _ = fmt.Fprintf(stderr, "This computer does not trust the certificate at %s.\nSHA-256: %s\nExpires: %s (a renewed certificate has to be confirmed again)\n",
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
	line, _ := in.ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		return errors.New("not confirmed, nothing was sent to the server")
	}
	return nil
}
