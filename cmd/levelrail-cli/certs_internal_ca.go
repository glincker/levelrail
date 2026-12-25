package main

import (
	"context"
	"crypto/x509"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const certsInternalCAUsage = `Usage:
  %[1]s certs internal-ca get [--format pem|cer|mobileconfig] [--out <file>] [flags]
  %[1]s certs internal-ca trust [--out <file>] [flags]
  %[1]s certs internal-ca trust --apply [flags]
  %[1]s certs internal-ca link [flags]

The root certificate that signs HTTPS for internal names, never its key. get prints or saves it:
cer is for Windows and Android, mobileconfig is a profile for iPhone, iPad and Mac. trust saves it
and prints the commands that trust it on your computer. With --apply it shows what will change,
asks, and then runs them. link prints addresses a phone can open for a few minutes without signing in.
`

// internalCAFormatFiles is the default file name per binary or profile format.
var internalCAFormatFiles = map[string]string{"cer": "levelrail-ca.cer", "mobileconfig": "levelrail-ca.mobileconfig"}

const defaultInternalCAFile = "root.pem"

type trustSteps struct {
	OS       string   `json:"os"`
	Commands []string `json:"commands"`
}

type internalCATrust struct {
	File        string       `json:"file"`
	Fingerprint string       `json:"fingerprint_sha256"`
	Steps       []trustSteps `json:"steps"`
	Note        string       `json:"note"`
}

const firefoxTrustNote = "Firefox keeps its own store (NSS): import the file under Settings, Certificates, View Certificates, Authorities."

// internalCATrustSteps lists every OS with the one matching goos and osRelease first.
func internalCATrustSteps(file, goos, osRelease string) []trustSteps {
	// ref: 430ae14c100b
	f := file
	if strings.ContainsAny(f, " \t'\"$`;&|()<>*?\x5c") {
		f = "'" + strings.ReplaceAll(f, "'", `'\''`) + "'"
	}
	steps := []trustSteps{
		{"macOS", []string{"sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain " + f}},
		{"Debian or Ubuntu", []string{"sudo cp " + f + " " + debianTrustFile, "sudo update-ca-certificates"}},
		{"Fedora or RHEL", []string{"sudo cp " + f + " " + fedoraTrustFile, "sudo update-ca-trust"}},
		{"Windows (as administrator)", []string{`certutil -addstore -f ROOT "` + file + `"`}},
	}
	first := 1
	switch {
	case goos == "darwin":
		first = 0
	case goos == "windows":
		first = 3
	case strings.Contains(osRelease, "fedora") || strings.Contains(osRelease, "rhel"):
		first = 2
	}
	current := steps[first]
	return append([]trustSteps{current}, slices.Delete(steps, first, first+1)...)
}

func runCertsInternalCA(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || !slices.Contains([]string{"get", "trust", "link"}, args[0]) {
		_, _ = fmt.Fprintf(stderr, certsInternalCAUsage, prog)
		return exitUsage
	}
	verb := args[0]
	var out string
	format, apply := "pem", false
	usage := fmt.Sprintf(certsInternalCAUsage, prog) + "\nFlags:\n  --out string       file to write the certificate to (trust default: " + defaultInternalCAFile + ")\n  --format string    get: pem, cer or mobileconfig (default pem)\n  --apply            trust: show the changes, ask, then make them\n" + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs internal-ca "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		switch verb {
		case "get":
			fs.StringVar(&format, "format", "pem", "pem, cer or mobileconfig")
			fs.StringVar(&out, "out", "", "file to write the certificate to")
		case "trust":
			fs.BoolVar(&apply, "apply", false, "show the changes, ask, then make them")
			fs.StringVar(&out, "out", "", "file to write the certificate to")
		}
	})
	if !ok {
		return code
	}
	if verb == "link" {
		return certsInternalCALink(c)
	}
	if format != "pem" {
		return certsInternalCADownload(c, format, out)
	}
	ca, err := c.client.GetInternalCA(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("internal certificate authority: %w", err))
	}
	var cert *x509.Certificate
	if verb == "trust" {
		if cert, err = checkedInternalCA(ca); err != nil {
			return c.fail(fmt.Errorf("internal certificate authority: %w", err))
		}
		ca.PEM = string(internalCAPEM(cert))
		if out == "" && !apply {
			out = defaultInternalCAFile
		}
	}
	if out != "" {
		if err := os.WriteFile(out, []byte(ca.PEM), 0o644); err != nil { //nolint:gosec // CA certificates are public
			return c.fail(fmt.Errorf("write %s: %w", out, err))
		}
	}
	if apply {
		return applyInternalCATrust(c, ca, cert)
	}
	if verb == "trust" {
		return certsInternalCATrust(c, ca, out)
	}
	return c.render(ca, func() {
		if out == "" {
			_, _ = fmt.Fprint(c.stdout, ca.PEM)
			_, _ = fmt.Fprintf(c.stderr, "SHA-256 %s\n", ca.Fingerprint)
			return
		}
		_, _ = fmt.Fprintf(c.stdout, "Saved %s\nSubject:  %s\nExpires:  %s\nSHA-256:  %s\n", out, ca.Subject, ca.NotAfter, ca.Fingerprint)
		if len(ca.Hosts) > 0 {
			_, _ = fmt.Fprintf(c.stdout, "Signs:    %s\n", strings.Join(ca.Hosts, ", "))
		}
	})
}

func certsInternalCATrust(c cliCall, ca apiclient.InternalCA, file string) int {
	res := internalCATrust{File: file, Fingerprint: ca.Fingerprint, Steps: internalCATrustSteps(file, runtime.GOOS, readOSRelease()), Note: firefoxTrustNote}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "Saved %s\nSHA-256: %s\n\nRun the commands for your computer (nothing was run for you, --apply does it after asking):\n", file, ca.Fingerprint)
		for _, s := range res.Steps {
			_, _ = fmt.Fprintf(c.stdout, "\n%s\n", s.OS)
			for _, cmd := range s.Commands {
				_, _ = fmt.Fprintf(c.stdout, "  %s\n", cmd)
			}
		}
		_, _ = fmt.Fprintf(c.stdout, "\n%s\n", res.Note)
	})
}

// certsInternalCADownload saves the formats a terminal cannot show.
func certsInternalCADownload(c cliCall, format, out string) int {
	name, ok := internalCAFormatFiles[format]
	if !ok {
		return c.invalid("--format must be pem, cer or mobileconfig")
	}
	if out == "" {
		out = name
	}
	body, err := c.client.DownloadInternalCAFile(context.Background(), format)
	if err != nil {
		return c.fail(fmt.Errorf("internal certificate authority: %w", err))
	}
	if err := os.WriteFile(out, body, 0o644); err != nil { //nolint:gosec // CA certificates are public
		return c.fail(fmt.Errorf("write %s: %w", out, err))
	}
	return c.render(map[string]string{"file": out, "format": format}, func() {
		_, _ = fmt.Fprintf(c.stdout, "Saved %s\n", out)
	})
}

type internalCAPhoneLinks struct {
	IPhone      string `json:"iphone_url"`
	Android     string `json:"android_url"`
	ExpiresAt   string `json:"expires_at"`
	Fingerprint string `json:"fingerprint_sha256"`
}

// phoneBaseURL prefers HTTPS, then an address a phone can open: it never reaches this computer's loopback.
func phoneBaseURL(apiURL, dashboardURL string) string {
	base := apiURL
	for _, u := range []string{dashboardURL, apiURL} {
		if u != "" && !isLoopbackURL(u) {
			base = u
			if !plainHTTPOverNetwork(u) {
				break
			}
		}
	}
	return strings.TrimRight(base, "/")
}

func plainHTTPOverNetwork(rawURL string) bool {
	return !strings.HasPrefix(strings.ToLower(rawURL), "https://") && !isLoopbackURL(rawURL)
}

func certsInternalCALink(c cliCall) int {
	ctx := context.Background()
	ca, err := c.client.GetInternalCA(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("internal certificate authority: %w", err))
	}
	link, err := c.client.GetInternalCALink(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("internal certificate authority link: %w", err))
	}
	base := phoneBaseURL(c.client.BaseURL(), link.DashboardURL)
	res := internalCAPhoneLinks{IPhone: base + link.ProfilePath, Android: base + link.CertificatePath, ExpiresAt: link.ExpiresAt, Fingerprint: ca.Fingerprint}
	if plainHTTPOverNetwork(base) {
		_, _ = fmt.Fprintln(c.stderr, "Warning: this address is plain HTTP, so someone on the network could swap the certificate. Use an HTTPS address, or compare the SHA-256 on the phone's certificate details screen before you trust it.")
	}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "iPhone, iPad:  %s\nAndroid:       %s\nExpires:       %s\nSHA-256:       %s\n", res.IPhone, res.Android, res.ExpiresAt, res.Fingerprint)
		if isLoopbackURL(base) {
			_, _ = fmt.Fprintln(c.stderr, "A phone cannot open this address: use --api-url with the server's network address.")
		}
	})
}
