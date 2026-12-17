package main

import (
	"context"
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
  %[1]s certs internal-ca get [--out <file>] [flags]
  %[1]s certs internal-ca trust [--out <file>] [flags]

The root certificate that signs HTTPS for internal names. get prints or saves it. trust saves it
and prints the commands that trust it on your computer; it never runs them.
`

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
		{"Debian or Ubuntu", []string{"sudo cp " + f + " /usr/local/share/ca-certificates/levelrail-internal.crt", "sudo update-ca-certificates"}},
		{"Fedora or RHEL", []string{"sudo cp " + f + " /etc/pki/ca-trust/source/anchors/levelrail-internal.crt", "sudo update-ca-trust"}},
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
	if len(args) == 0 || (args[0] != "get" && args[0] != "trust") {
		_, _ = fmt.Fprintf(stderr, certsInternalCAUsage, prog)
		return exitUsage
	}
	verb := args[0]
	var out string
	usage := fmt.Sprintf(certsInternalCAUsage, prog) + "\nFlags:\n  --out string       file to write the certificate to (trust default: " + defaultInternalCAFile + ")\n" + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs internal-ca "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&out, "out", "", "file to write the certificate to")
	})
	if !ok {
		return code
	}
	ca, err := c.client.GetInternalCA(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("internal certificate authority: %w", err))
	}
	if verb == "trust" && out == "" {
		out = defaultInternalCAFile
	}
	if out != "" {
		if err := os.WriteFile(out, []byte(ca.PEM), 0o644); err != nil { //nolint:gosec // CA certificates are public
			return c.fail(fmt.Errorf("write %s: %w", out, err))
		}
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
	var osRelease []byte
	if runtime.GOOS == "linux" {
		osRelease, _ = os.ReadFile("/etc/os-release") // missing file just keeps the Debian default
	}
	res := internalCATrust{File: file, Fingerprint: ca.Fingerprint, Steps: internalCATrustSteps(file, runtime.GOOS, string(osRelease)), Note: firefoxTrustNote}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "Saved %s\nSHA-256: %s\n\nRun the commands for your computer (nothing was run for you):\n", file, ca.Fingerprint)
		for _, s := range res.Steps {
			_, _ = fmt.Fprintf(c.stdout, "\n%s\n", s.OS)
			for _, cmd := range s.Commands {
				_, _ = fmt.Fprintf(c.stdout, "  %s\n", cmd)
			}
		}
		_, _ = fmt.Fprintf(c.stdout, "\n%s\n", res.Note)
	})
}
