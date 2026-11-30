package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/version"
)

func testLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func TestIdentityFilePath_Default(t *testing.T) {
	t.Setenv("APP_AGENT_IDENTITY_FILE", "")
	if got := identityFilePath(); got != defaultIdentityPath() {
		t.Errorf("identityFilePath() = %q, want %q", got, defaultIdentityPath())
	}
}

func TestIdentityFilePath_EnvOverride(t *testing.T) {
	t.Setenv("APP_AGENT_IDENTITY_FILE", "/custom/path.json")
	if got := identityFilePath(); got != "/custom/path.json" {
		t.Errorf("identityFilePath() = %q, want /custom/path.json", got)
	}
}

func TestLoadOrEnroll_LoadsExistingIdentity_NeverCallsEnroll(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	want := &agent.Identity{NodeID: "node-1", ClientCertPEM: []byte("cert"), ClientKeyPEM: []byte("key"), CACertPEM: []byte("ca")}
	if err := agent.NewIdentityFile(path).Save(want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	// addr is deliberately unreachable: if loadOrEnroll tried to dial
	// it, this test would hang or fail on a connection error instead of
	// returning quickly, proving the existing identity was used instead.
	got, err := loadOrEnroll(context.Background(), "127.0.0.1:1", path, testLogger())
	if err != nil {
		t.Fatalf("loadOrEnroll() error = %v", err)
	}
	if got.NodeID != "node-1" {
		t.Errorf("NodeID = %q, want node-1", got.NodeID)
	}
}

func TestLoadOrEnroll_NoIdentityNoToken_Errors(t *testing.T) {
	t.Setenv("APP_JOIN_TOKEN", "")
	path := filepath.Join(t.TempDir(), "identity.json")

	_, err := loadOrEnroll(context.Background(), "127.0.0.1:1", path, testLogger())
	if err == nil {
		t.Fatal("loadOrEnroll() error = nil, want an error when no identity exists and no join token is set")
	}
}

func issuedIdentity(t *testing.T, ca *agent.CA, validFor time.Duration) *agent.Identity {
	t.Helper()
	keyPEM, csr, err := agent.NewKeyAndCSR("node-1")
	if err != nil {
		t.Fatalf("NewKeyAndCSR() error = %v", err)
	}
	issued, err := ca.SignClientCSR("node-1", csr, validFor, time.Now())
	if err != nil {
		t.Fatalf("SignClientCSR() error = %v", err)
	}
	return &agent.Identity{NodeID: "node-1", ClientCertPEM: issued.PEM, ClientKeyPEM: keyPEM, CACertPEM: ca.CertPEM()}
}

func TestAdoptIdentityFromDisk(t *testing.T) {
	ca, err := agent.GenerateCA()
	if err != nil {
		t.Fatalf("GenerateCA() error = %v", err)
	}
	expired := issuedIdentity(t, ca, -time.Minute)
	fresh := issuedIdentity(t, ca, time.Hour)

	tests := []struct {
		name   string
		onDisk *agent.Identity
		want   bool
	}{
		{"re-enrolled identity on disk is adopted", fresh, true},
		{"same identity is not adopted again", expired, false},
		{"expired identity on disk is ignored", issuedIdentity(t, ca, -time.Hour), false},
		{"no identity file", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := agent.NewIdentityFile(filepath.Join(t.TempDir(), "identity.json"))
			if tt.onDisk != nil {
				if err := file.Save(tt.onDisk); err != nil {
					t.Fatalf("Save() error = %v", err)
				}
			}
			holder := agent.NewIdentityHolder(expired)
			if got := adoptIdentityFromDisk(holder, file, testLogger()); got != tt.want {
				t.Fatalf("adoptIdentityFromDisk() = %v, want %v", got, tt.want)
			}
			if tt.want && holder.Current() == expired {
				t.Error("holder was not switched to the identity on disk")
			}
		})
	}
}

func TestRunReenroll_RequiresToken(t *testing.T) {
	t.Setenv("APP_REENROLL_TOKEN", "")
	if err := runReenroll(context.Background(), "127.0.0.1:1", filepath.Join(t.TempDir(), "identity.json"), testLogger()); err == nil {
		t.Fatal("runReenroll() error = nil, want an error without APP_REENROLL_TOKEN")
	}
}

func TestFloatFromEnv(t *testing.T) {
	for _, tt := range []struct {
		raw  string
		want float64
	}{{"0.5", 0.5}, {"", 0}, {"nope", 0}} {
		t.Setenv("APP_AGENT_CERT_RENEW_FRACTION", tt.raw)
		if got := floatFromEnv("APP_AGENT_CERT_RENEW_FRACTION"); got != tt.want {
			t.Errorf("floatFromEnv(%q) = %v, want %v", tt.raw, got, tt.want)
		}
	}
}

func TestLoadOrEnroll_UnwritableIdentityDirFailsBeforeJoin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no directory mode bits to make the dir read-only")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // read-only dir needs the x bit
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // restore so TempDir can clean up
	t.Setenv("APP_JOIN_TOKEN", "tok")
	t.Setenv("APP_NODE_NAME", "n1")

	// The address is unreachable: reaching the dial would mean the token was spent.
	_, err := loadOrEnroll(context.Background(), "127.0.0.1:1", filepath.Join(dir, "identity.json"), testLogger())
	if err == nil || !strings.Contains(err.Error(), "join token was not used") {
		t.Fatalf("loadOrEnroll() error = %v, want the preflight error", err)
	}
}

func TestRequirePinOrOptOut(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	t.Setenv(envAllowUnpinnedEnroll, "")
	if err := requirePinOrOptOut(logger); err == nil {
		t.Fatal("unpinned enrollment must be refused by default")
	}
	t.Setenv(envAllowUnpinnedEnroll, "1")
	if err := requirePinOrOptOut(logger); err != nil {
		t.Fatalf("explicit opt-out should be allowed, got %v", err)
	}
}

func TestLogPlatformLimits(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	logPlatformLimits(logger, "linux")
	if buf.Len() != 0 {
		t.Fatalf("linux must log nothing, got %q", buf.String())
	}
	logPlatformLimits(logger, "darwin")
	if !strings.Contains(buf.String(), "not supported on macOS") {
		t.Fatalf("darwin log missing: %q", buf.String())
	}
}

func TestHandleInfoArgs(t *testing.T) {
	var out bytes.Buffer
	if !handleInfoArgs([]string{"--version"}, &out) || strings.TrimSpace(out.String()) != version.Version {
		t.Fatalf("version output %q", out.String())
	}
	out.Reset()
	if !handleInfoArgs([]string{"-h"}, &out) || !strings.Contains(out.String(), "APP_CONTROL_PLANE_ADDR") {
		t.Fatalf("help output %q", out.String())
	}
	if handleInfoArgs(nil, &out) || handleInfoArgs([]string{"reenroll"}, &out) {
		t.Fatal("must not swallow normal args")
	}
}
