package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestStdinSecretReadersHideEchoAndPath(t *testing.T) {
	prevIn, prevTTY, prevPrompt := stdinSource, lockStdinIsTTY, promptHidden
	t.Cleanup(func() { stdinSource, lockStdinIsTTY, promptHidden = prevIn, prevTTY, prevPrompt })
	stdinSource = strings.NewReader("echoed")
	lockStdinIsTTY = func(io.Reader) bool { return true }
	var typed []string
	promptHidden = func(io.Writer, string) (string, error) {
		if len(typed) == 0 {
			return "", io.EOF
		}
		line := typed[0]
		typed = typed[1:]
		return line, nil
	}
	const pem = "-----BEGIN PRIVATE KEY-----\nfake\n-----END PRIVATE KEY-----"
	noEnv := func(string) (string, bool) { return "", false }
	readers := map[string]func(path string) (string, error){
		"token file":  readSecretFileOrStdin,
		"sandbox key": func(p string) (string, error) { return readSandboxKey(p, io.Discard) },
		"invitation":  (&serverLinkCmd{stderr: io.Discard}).readInvitation,
		"dns":         func(p string) (string, error) { return readProviderCredential(p, stdinSource) },
		"redis":       func(p string) (string, error) { return readRedisValueFile("value-file", p) },
		"block":       readSecretBlockOrStdin,
		"field file":  func(p string) (string, error) { m, err := readFieldFile(p, stdinSource); return m["a"], err },
		"oracle key":  func(p string) (string, error) { return readOraclePrivateKey(p, stdinSource) },
		"github key":  func(p string) (string, error) { return readGitHubAppKey(p, stdinSource, noEnv) },
	}
	for name, read := range readers {
		typed = []string{"typed-fake"}
		switch name {
		case "field file":
			typed = []string{"{", `"a":"typed-fake"`, "}"}
		case "oracle key", "github key":
			typed = strings.Split(pem, "\n")
		}
		if got, err := read("-"); err != nil || !strings.Contains(got, "fake") {
			t.Errorf("%s: terminal stdin was not prompted hidden: %v", name, err)
		}
		mistaken := filepath.Join(t.TempDir(), "fake-credential-as-path")
		if _, err := read(mistaken); err == nil || strings.Contains(err.Error(), "fake-credential-as-path") {
			t.Errorf("%s: read error = %v, want one without the path", name, err)
		}
	}
}
