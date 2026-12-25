package main

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	debianTrustFile = "/usr/local/share/ca-certificates/levelrail-internal.crt"
	fedoraTrustFile = "/etc/pki/ca-trust/source/anchors/levelrail-internal.crt"
)

// trustPlan is everything --apply does on this computer, shown before anything runs.
type trustPlan struct {
	Target   string // where the certificate ends up
	File     string // certificate file it writes, empty for a system keychain or store
	Commands [][]string
	Undo     []string
}

// runTrustCommand runs one planned command; tests replace it so no trust store is ever touched.
var runTrustCommand = func(ctx context.Context, argv []string, stderr io.Writer) error {
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, bin, argv[1:]...) //nolint:gosec // fixed argv from planInternalCATrust
	// sudo asks for the password on the terminal; output goes to stderr so JSON stays clean.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stderr, stderr
	return cmd.Run()
}

// checkedInternalCA parses what the server sent instead of believing its fingerprint field.
func checkedInternalCA(ca apiclient.InternalCA) (*x509.Certificate, error) {
	// ref: cfe7cdd28f99
	block, rest := pem.Decode([]byte(ca.PEM))
	if block == nil || block.Type != "CERTIFICATE" || strings.TrimSpace(string(rest)) != "" {
		return nil, errors.New("the server did not send exactly one certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse the certificate: %w", err)
	}
	if !cert.IsCA {
		return nil, errors.New("the certificate is not a certificate authority")
	}
	sum := sha256.Sum256(cert.Raw)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.ReplaceAll(ca.Fingerprint, ":", "")) {
		return nil, errors.New("the certificate does not match the fingerprint the server reported")
	}
	return cert, nil
}

// internalCAPEM encodes only the checked certificate, so text or headers around it never reach a trust store.
func internalCAPEM(cert *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
}

// planInternalCATrust refuses systems it does not know, a guessed trust store is worse than none.
func planInternalCATrust(goos, osRelease, file, serial string, root bool) (trustPlan, error) {
	sudo := func(argv ...string) []string {
		if root {
			return argv
		}
		return append([]string{"sudo"}, argv...)
	}
	switch {
	case goos == "darwin":
		return trustPlan{
			Target:   "the macOS System keychain, for every user of this Mac",
			Commands: [][]string{sudo("security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", file)},
			Undo:     []string{"open Keychain Access, System, Certificates and delete the certificate"},
		}, nil
	case goos == "windows":
		return trustPlan{
			Target:   "the Trusted Root Certification Authorities store, for every user of this computer",
			Commands: [][]string{{"certutil", "-addstore", "-f", "ROOT", file}},
			Undo:     []string{"certutil -delstore ROOT " + serial},
		}, nil
	case goos == "linux" && (strings.Contains(osRelease, "fedora") || strings.Contains(osRelease, "rhel")):
		return trustPlan{
			Target: "the system trust store, for every user of this computer", File: fedoraTrustFile,
			Commands: [][]string{sudo("cp", file, fedoraTrustFile), sudo("update-ca-trust")},
			Undo:     []string{"sudo rm " + fedoraTrustFile, "sudo update-ca-trust"},
		}, nil
	case goos == "linux" && (strings.Contains(osRelease, "debian") || strings.Contains(osRelease, "ubuntu")):
		return trustPlan{
			Target: "the system trust store, for every user of this computer", File: debianTrustFile,
			Commands: [][]string{sudo("cp", file, debianTrustFile), sudo("update-ca-certificates")},
			Undo:     []string{"sudo rm " + debianTrustFile, "sudo update-ca-certificates --fresh"},
		}, nil
	}
	return trustPlan{}, newValidationError("--apply supports macOS, Windows, Debian, Ubuntu, Fedora and RHEL: run without --apply and follow your system's own steps")
}

func printTrustPlan(w io.Writer, p trustPlan, ca apiclient.InternalCA, cert *x509.Certificate, apiURL string, replaces bool) {
	_, _ = fmt.Fprintf(w, "This will change your computer.\n\n  Certificate  %q\n  SHA-256      %s\n  Expires      %s\n  From         %s\n  Added to     %s\n",
		cert.Subject.String(), ca.Fingerprint, cert.NotAfter.UTC().Format(time.DateOnly), apiURL, p.Target)
	if replaces {
		_, _ = fmt.Fprintf(w, "  Replaces     %s, which already exists\n", p.File)
	}
	_, _ = fmt.Fprintln(w, "\nCommands to run, with administrator rights:")
	for _, argv := range p.Commands {
		_, _ = fmt.Fprintf(w, "  %s\n", strings.Join(argv, " "))
	}
	_, _ = fmt.Fprintf(w, "\nTo undo it later:\n  %s\n\n", strings.Join(p.Undo, "\n  "))
	if plainHTTPOverNetwork(apiURL) {
		_, _ = fmt.Fprintln(w, "Warning: this came over plain HTTP, so someone on the network could have swapped it.")
	}
	_, _ = fmt.Fprintln(w, "Whoever controls this server can then sign a certificate for any site this computer visits.\nCompare the SHA-256 with the one in the dashboard, under Domains, Certificates.")
}

// applyInternalCATrust shows the plan, always asks, then runs it. There is no flag that skips the question.
func applyInternalCATrust(c cliCall, ca apiclient.InternalCA, cert *x509.Certificate) int {
	// A private folder, so nobody else can swap the file between the question and the copy.
	dir, err := os.MkdirTemp("", "internal-ca-")
	if err != nil {
		return c.fail(fmt.Errorf("create a temporary folder: %w", err))
	}
	defer func() { _ = os.RemoveAll(dir) }()
	file := filepath.Join(dir, "root.crt")
	if err := os.WriteFile(file, internalCAPEM(cert), 0o644); err != nil { //nolint:gosec // CA certificates are public
		return c.fail(fmt.Errorf("write %s: %w", file, err))
	}
	plan, err := planInternalCATrust(runtime.GOOS, readOSRelease(), file, cert.SerialNumber.Text(16), os.Geteuid() == 0)
	if err != nil {
		return c.fail(err)
	}
	replaces := false
	if plan.File != "" {
		_, statErr := os.Stat(plan.File)
		replaces = statErr == nil
	}
	printTrustPlan(c.stderr, plan, ca, cert, c.client.BaseURL(), replaces)
	if dryRunRequested {
		_, _ = fmt.Fprintln(c.stderr, "Dry run: nothing was changed.")
		return exitOK
	}
	if err := confirmAction(stdinSource, c.stderr, "Trust this certificate", false, "--apply in an interactive terminal"); err != nil {
		return c.fail(err)
	}
	if err := runTrustPlan(context.Background(), plan, c.stderr); err != nil {
		return c.fail(err)
	}
	res := internalCAApplied{Applied: true, Fingerprint: ca.Fingerprint, Target: plan.Target, Undo: plan.Undo, Note: firefoxTrustNote}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "Trusted. Restart your browser to pick it up.\n%s\n", res.Note)
	})
}

type internalCAApplied struct {
	Applied     bool     `json:"applied"`
	Fingerprint string   `json:"fingerprint_sha256"`
	Target      string   `json:"target"`
	Undo        []string `json:"undo"`
	Note        string   `json:"note"`
}

// runTrustPlan stops at the first failure and says what already ran, so a half change is never silent.
func runTrustPlan(ctx context.Context, plan trustPlan, stderr io.Writer) error {
	for i, argv := range plan.Commands {
		if err := runTrustCommand(ctx, argv, stderr); err != nil {
			hint := "nothing was changed before it"
			if i > 0 {
				hint = "earlier commands did run, to undo them: " + strings.Join(plan.Undo, "; ")
			} else if runtime.GOOS == "windows" {
				hint = "open the terminal as administrator and try again"
			}
			return fmt.Errorf("%s: %w (%s)", strings.Join(argv, " "), err, hint)
		}
	}
	return nil
}

func readOSRelease() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	b, _ := os.ReadFile("/etc/os-release") // a missing file reads as an unknown system
	return string(b)
}
