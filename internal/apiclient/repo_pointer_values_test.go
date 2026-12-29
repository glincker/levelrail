package apiclient

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRepoPointer_OddValuesNeverReachASuggestedCommand(t *testing.T) {
	cases := []struct{ name, body, wantCommand, notIn string }{
		{"plain", "profile=work\napi_url=https://a.example.com\n", "--api-url https://a.example.com", "'"},
		{"address is quoted", "profile=work\napi_url=https://a.example.com/$(id);x\n", "--api-url 'https://a.example.com/$(id);x'", "--api-url https"},
		{"profile is refused", "profile=work; id\napi_url=https://a.example.com\n", "profile name", "; id"},
		{"profile that looks like a flag", "profile=--force\n", "profile name", "--force"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setTestHome(t, t.TempDir())
			dir := t.TempDir()
			t.Chdir(dir)
			if err := os.Mkdir(filepath.Join(dir, ".levelrail"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, RepoPointerPath), []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			profile, _ := ResolveProfileSource("", lookupFrom(nil))
			m, bad := FindPointerMismatch("", lookupFrom(nil), "cli", profile)
			if !bad {
				t.Fatal("pointer was accepted")
			}
			if got := m.NextCommand(); !strings.Contains(got, tc.wantCommand) || strings.Contains(got, tc.notIn) {
				t.Errorf("next command = %q", got)
			}
			if got := m.Error(); strings.Contains(got, tc.notIn) {
				t.Errorf("message = %q", got)
			}
		})
	}
}

func TestReadCredentialsFile_ServerIdentityIsPrintable(t *testing.T) {
	setTestHome(t, t.TempDir())
	dir, err := ConfigDir("cli")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "[default]\nAPP_SERVER_NAME=Zoë\x1b[2J\u202e box\nAPP_INSTANCE_ID=in\u009bst\nAPP_SERVER_FINGERPRINT=ab\x07cd\n"
	if err := os.WriteFile(filepath.Join(dir, CredentialsFileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := ReadCredentialsFile("cli", DefaultProfile)
	if err != nil || c.ServerName != "Zoë[2J box" || c.InstanceID != "inst" || c.Fingerprint != "abcd" {
		t.Fatalf("got %+v, %v", c, err)
	}
}
