package diagnose

import (
	"slices"
	"strings"
	"testing"
)

func TestRound3Causes(t *testing.T) {
	cases := []struct {
		name, log, code, wantText string
	}{
		{"glibc on debian", "node: /lib/x86_64-linux-gnu/libc.so.6: version `GLIBC_2.38' not found (required by /app/x.node)", CauseLibcMismatch, "newer release"},
		{"glibc loader on alpine", "Error loading shared library ld-linux-x86-64.so.2: No such file or directory (needed by /app/x.node)", CauseLibcMismatch, "Debian based"},
		{"illegal instruction", "Illegal instruction (core dumped)", CauseIllegalCPUCode, "-march=native"},
		{"segfault", "Segmentation fault (core dumped)", CauseNativeCrash, "native modules"},
		{"postgres full", "FATAL:  sorry, too many clients already", CauseDatabaseConnectionLimit, "pooler"},
		{"external host", "Error: getaddrinfo ENOTFOUND api.example.com", CauseHostNotResolved, "external host"},
		{"laravel key", "No application encryption key has been specified.", CauseAppKeyMissing, "APP_KEY --generate laravel"},
		{"rails key", "Missing `secret_key_base` for 'production' environment", CauseAppKeyMissing, "SECRET_KEY_BASE --generate hex"},
		{"csrf", "Forbidden (Origin checking failed - https://evil.example does not match any trusted origins.)", CauseCSRFOriginRefused, "CSRF_TRUSTED_ORIGINS"},
		{"read only", "Error: EROFS: read-only file system, open '/app/data/x.db'", CauseReadOnlyFilesystem, "/app/data"},
		{"untrusted ca", `Get "https://git.internal": x509: certificate signed by unknown authority`, CauseUntrustedCert, "SSL_CERT_FILE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := findCause(Analyze(Input{RecentLogLines: logs(tc.log)}), tc.code)
			if c == nil {
				t.Fatalf("missing %s", tc.code)
			}
			text := c.Explanation + c.Fixes[0].Label + c.Fixes[0].Hint
			if !strings.Contains(text, tc.wantText) {
				t.Errorf("%q lacks %q", text, tc.wantText)
			}
			if tc.code == CauseCSRFOriginRefused && strings.Contains(c.Fixes[0].Hint, "evil.example") {
				t.Error("the caller's origin must not be proposed")
			}
		})
	}
}

func TestRound3GoPanicIsNotNativeCrash(t *testing.T) {
	got := codes(Analyze(Input{RecentLogLines: logs("[signal SIGSEGV: segmentation violation code=0x1 addr=0x0]")}))
	if slices.Contains(got, CauseNativeCrash) {
		t.Errorf("got %v", got)
	}
}

func TestUnresolvedShortNameListsLinkedDatabase(t *testing.T) {
	in := Input{RecentLogLines: logs("Error: getaddrinfo ENOTFOUND db"), Facts: Facts{Databases: []DatabaseFact{{Name: "main", Host: "db-main"}}}}
	res := ApplyHostFacts(Diagnose(in), in)
	c := findCause(res.Causes, CauseDependencyUnreachable)
	if c == nil || !strings.Contains(c.Explanation, "db-main") {
		t.Fatalf("got %+v", res.Causes)
	}
}

func TestPlatformErrorsAreNotBlamedOnTheApp(t *testing.T) {
	for _, text := range []string{
		"pull image: lookup registry.example.com: no such host",
		"pull image: x509: certificate signed by unknown authority",
	} {
		for _, c := range Analyze(Input{Attempt: &AttemptInput{Error: text}}) {
			if c.Code == CauseHostNotResolved || c.Code == CauseUntrustedCert {
				t.Errorf("%q: got app cause %s", text, c.Code)
			}
		}
	}
}

func TestLogPathIsNotRepeatedUnlessPlain(t *testing.T) {
	for _, bad := range []string{"/data/" + strings.Repeat("a", 5000) + "/x", "/data/\x1b[2Jboo/x", "relative/x"} {
		for _, text := range []string{"Read-only file system: '" + bad + "'", "EACCES: permission denied, open '" + bad + "'"} {
			causes := Analyze(Input{RecentLogLines: []string{text}})
			if len(causes) == 0 {
				t.Fatalf("no cause for a %d byte line", len(text))
			}
			for _, c := range causes {
				headline := c.Explanation
				for _, fix := range c.Fixes {
					headline += fix.Label
				}
				if len(headline) > 600 || strings.ContainsRune(headline, '\x1b') || strings.Contains(headline, "relative") {
					t.Errorf("%s repeats the log path: %d bytes", c.Code, len(headline))
				}
			}
		}
	}
}
