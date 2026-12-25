package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func testInternalCA(t *testing.T, isCA bool) apiclient.InternalCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Lab Root"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: isCA, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	return apiclient.InternalCA{PEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), Fingerprint: hex.EncodeToString(sum[:])}
}

// recordTrustCommands swaps the runner so no test can reach a real trust store.
func recordTrustCommands(t *testing.T, failAt int) *[]string {
	t.Helper()
	var ran []string
	old := runTrustCommand
	t.Cleanup(func() { runTrustCommand = old })
	runTrustCommand = func(_ context.Context, argv []string, _ io.Writer) error {
		ran = append(ran, strings.Join(argv, " "))
		if len(ran) == failAt {
			return errors.New("exit status 1")
		}
		return nil
	}
	return &ran
}

func internalCAServer(t *testing.T, ca apiclient.InternalCA) string {
	t.Helper()
	return internalCAServerAt(t, ca, "https://dash.example.com")
}

func internalCAServerAt(t *testing.T, ca apiclient.InternalCA, dashboardURL string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/tls/internal-ca":
			_ = json.NewEncoder(w).Encode(ca)
		case "/api/v1/tls/internal-ca/link":
			_ = json.NewEncoder(w).Encode(apiclient.InternalCALink{ProfilePath: "/p.mobileconfig", CertificatePath: "/c.cer", DashboardURL: dashboardURL})
		case "/api/v1/tls/internal-ca/file":
			_, _ = io.WriteString(w, "format "+r.URL.Query().Get("format")) //nolint:gosec // test server, plain text read by the CLI
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func runInternalCACLI(url string, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	env := func(string) (string, bool) { return "", false }
	code = runCerts("cli", append(append([]string{"internal-ca"}, args...), "--api-url", url, "--token", "t"), &out, &errOut, env)
	return code, out.String(), errOut.String()
}

func TestInternalCATrustApplyNeverRunsWithoutAnAnswer(t *testing.T) {
	ran := recordTrustCommands(t, 0)
	old := stdinSource
	t.Cleanup(func() { stdinSource = old })
	stdinSource = strings.NewReader("y\n")
	code, _, _ := runInternalCACLI(internalCAServer(t, testInternalCA(t, true)), "trust", "--apply")
	if code == exitOK || len(*ran) != 0 {
		t.Fatalf("exit %d, ran %v: a pipe must not count as a yes", code, *ran)
	}
	oldDry := dryRunRequested
	t.Cleanup(func() { dryRunRequested = oldDry })
	runInternalCACLI(internalCAServer(t, testInternalCA(t, true)), "trust", "--apply", "--dry-run")
	if len(*ran) != 0 {
		t.Fatalf("dry run ran %v", *ran)
	}
}

func TestCheckedInternalCA(t *testing.T) {
	good := testInternalCA(t, true)
	if _, err := checkedInternalCA(good); err != nil {
		t.Fatalf("valid CA refused: %v", err)
	}
	wrongPrint, two := good, good
	wrongPrint.Fingerprint = strings.Repeat("00", 32)
	two.PEM += testInternalCA(t, true).PEM
	for name, ca := range map[string]apiclient.InternalCA{
		"not a CA": testInternalCA(t, false), "wrong fingerprint": wrongPrint, "two certificates": two, "empty": {},
	} {
		if _, err := checkedInternalCA(ca); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestInternalCATrustWritesOnlyTheCheckedCertificate(t *testing.T) {
	ca := testInternalCA(t, true)
	clean := ca.PEM
	ca.PEM = "text a trust store may read\n" + strings.Replace(clean, "-----\n", "-----\nX-Extra: 1\n\n", 1)
	url := internalCAServer(t, ca)
	recordTrustCommands(t, 0)
	oldDry := dryRunRequested
	t.Cleanup(func() { dryRunRequested = oldDry })
	for _, extra := range [][]string{nil, {"--apply", "--dry-run"}} {
		file := filepath.Join(t.TempDir(), "root.pem")
		code, _, errOut := runInternalCACLI(url, append([]string{"trust", "--out", file}, extra...)...)
		b, err := os.ReadFile(file) //nolint:gosec // test temp file
		if err != nil || string(b) != clean {
			t.Errorf("%v: exit %d, wrote %q, %v %s", extra, code, b, err, errOut)
		}
	}
	cert, err := checkedInternalCA(ca)
	if err != nil || string(internalCAPEM(cert)) != clean {
		t.Errorf("internalCAPEM kept more than the certificate, %v", err)
	}
}

func TestPhoneBaseURL(t *testing.T) {
	for _, tc := range []struct{ api, dashboard, want string }{
		{"http://192.168.1.5:8080", "https://dash.lan/", "https://dash.lan"},
		{"https://api.lan", "http://192.168.1.5:8080", "https://api.lan"},
		{"http://127.0.0.1:8080", "http://dash.lan", "http://dash.lan"},
		{"http://192.168.1.5:8080", "https://localhost", "http://192.168.1.5:8080"},
		{"http://192.168.1.5:8080", "http://dash.lan", "http://192.168.1.5:8080"},
		{"http://localhost:8080", "", "http://localhost:8080"},
	} {
		if got := phoneBaseURL(tc.api, tc.dashboard); got != tc.want {
			t.Errorf("%s with %q = %s, want %s", tc.api, tc.dashboard, got, tc.want)
		}
	}
}

func TestPlanInternalCATrust(t *testing.T) {
	for _, tc := range []struct {
		name, goos, osRelease string
		root                  bool
		want                  string
	}{
		{"mac", "darwin", "", false, "sudo security add-trusted-cert -d -r trustRoot -k /Library/Keychains/System.keychain f"},
		{"ubuntu", "linux", "ID=ubuntu", false, "sudo cp f " + debianTrustFile + "|sudo update-ca-certificates"},
		{"rhel as root", "linux", `ID_LIKE="rhel fedora"`, true, "cp f " + fedoraTrustFile + "|update-ca-trust"},
		{"windows", "windows", "", false, "certutil -addstore -f ROOT f"},
		{"unknown linux", "linux", "ID=arch", false, ""},
		{"unknown os", "freebsd", "", false, ""},
	} {
		plan, err := planInternalCATrust(tc.goos, tc.osRelease, "f", "7", tc.root)
		if (err != nil) != (tc.want == "") {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		lines := make([]string, 0, len(plan.Commands))
		for _, argv := range plan.Commands {
			lines = append(lines, strings.Join(argv, " "))
		}
		if got := strings.Join(lines, "|"); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRunTrustPlanReportsAPartialChange(t *testing.T) {
	ran := recordTrustCommands(t, 2)
	plan, err := planInternalCATrust("linux", "ID=debian", "f", "7", false)
	if err != nil {
		t.Fatal(err)
	}
	err = runTrustPlan(context.Background(), plan, io.Discard)
	if err == nil || len(*ran) != 2 || !strings.Contains(err.Error(), "sudo rm "+debianTrustFile) {
		t.Fatalf("err = %v, ran %v", err, *ran)
	}
}

func TestInternalCALinkAndDownload(t *testing.T) {
	url := internalCAServer(t, testInternalCA(t, true))
	code, out, errOut := runInternalCACLI(url, "link")
	if code != exitOK || !strings.Contains(out, "https://dash.example.com/p.mobileconfig") {
		t.Fatalf("link: exit %d, %q %q", code, out, errOut)
	}
	if strings.Contains(errOut, "plain HTTP") {
		t.Errorf("an HTTPS link warned: %s", errOut)
	}
	if _, _, errOut := runInternalCACLI(internalCAServerAt(t, testInternalCA(t, true), "http://dash.lan"), "link"); !strings.Contains(errOut, "plain HTTP") {
		t.Errorf("a plain HTTP link did not warn: %q", errOut)
	}
	file := filepath.Join(t.TempDir(), "ca.cer")
	if code, _, errOut := runInternalCACLI(url, "get", "--format", "cer", "--out", file); code != exitOK {
		t.Fatalf("get: exit %d, %s", code, errOut)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "format cer" { //nolint:gosec // test temp file
		t.Fatalf("file = %q, %v", b, err)
	}
	if code, _, _ := runInternalCACLI(url, "get", "--format", "key"); code != exitValidation {
		t.Errorf("unknown format: exit %d, want %d", code, exitValidation)
	}
}
