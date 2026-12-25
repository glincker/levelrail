package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/plugin"
)

func addonsPackUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s addons pack sign --key-file PATH --publisher-key-id ID PACK.json
                                                  sign the manifest with an ed25519 key read from a file (base64 seed or private key), in place
  %[1]s addons pack verify --trusted-root PUBKEY_FILE PACK.json
                                                  check a signed pack the way the server does (PUBKEY_FILE holds one base64 public key); revocation is not checked
`, prog)
}

func runAddonsPack(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, addonsPackUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, addonsPackUsage(prog))
		return exitOK
	case "sign":
		return runAddonsPackSign(prog, args[1:], stdout, stderr)
	case "verify":
		return runAddonsPackVerify(prog, args[1:], stdout, stderr)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown addons pack subcommand %q\n\n%s", prog, args[0], addonsPackUsage(prog))
	return exitUsage
}

// parsePackArgs accepts flags before or after the single pack path.
func parsePackArgs(fs *flag.FlagSet, args []string) (string, bool) {
	pos, ok := parseInterleaved(fs, args, 1)
	if !ok {
		return "", false
	}
	return pos[0], true
}

// parseInterleaved accepts flags before or after exactly n positionals.
func parseInterleaved(fs *flag.FlagSet, args []string, n int) ([]string, bool) {
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, false
		}
		args = fs.Args()
		if len(args) > 0 {
			pos = append(pos, args[0])
			args = args[1:]
		}
	}
	return pos, len(pos) == n
}

func runAddonsPackSign(prog string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("addons pack sign", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFile := fs.String("key-file", "", "path to the ed25519 signing key file")
	keyID := fs.String("publisher-key-id", "", "publisher key id written into the pack")
	pack, ok := parsePackArgs(fs, args)
	if !ok || *keyFile == "" || *keyID == "" {
		_, _ = fmt.Fprintf(stderr, "%s: addons pack sign needs --key-file, --publisher-key-id and one pack file\n\n%s", prog, addonsPackUsage(prog))
		return exitUsage
	}
	// The key is only ever read from a file so it never lands in argv or shell history.
	if err := refuseOpenKeyFile(*keyFile); err != nil {
		return reportError(stdout, stderr, false, err)
	}
	keyRaw, err := os.ReadFile(*keyFile) //nolint:gosec // operator-chosen path
	if err != nil {
		return reportError(stdout, stderr, false, fmt.Errorf("read the key file: %w", err))
	}
	priv, err := addons.ParsePrivateKey(string(keyRaw))
	if err != nil {
		return reportError(stdout, stderr, false, err)
	}
	data, err := os.ReadFile(pack) //nolint:gosec // operator-chosen path
	if err != nil {
		return reportError(stdout, stderr, false, err)
	}
	signed, err := addons.SignPackFile(data, priv, *keyID)
	if err != nil {
		return reportError(stdout, stderr, false, newValidationError("%s: %v", pack, err))
	}
	if err := writeFileReplace(pack, signed); err != nil {
		return reportError(stdout, stderr, false, err)
	}
	_, _ = fmt.Fprintf(stdout, "signed %s with key id %s\n", pack, *keyID)
	return exitOK
}

func runAddonsPackVerify(prog string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("addons pack verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	rootFile := fs.String("trusted-root", "", "path to a file holding the trusted base64 public key")
	pack, ok := parsePackArgs(fs, args)
	if !ok || *rootFile == "" {
		_, _ = fmt.Fprintf(stderr, "%s: addons pack verify needs --trusted-root and one pack file\n\n%s", prog, addonsPackUsage(prog))
		return exitUsage
	}
	rootRaw, err := os.ReadFile(*rootFile) //nolint:gosec // operator-chosen path
	if err != nil {
		return reportError(stdout, stderr, false, fmt.Errorf("read the trusted root: %w", err))
	}
	pub, err := plugin.ParsePublicKey(string(rootRaw))
	if err != nil {
		return reportError(stdout, stderr, false, err)
	}
	data, err := os.ReadFile(pack) //nolint:gosec // operator-chosen path
	if err != nil {
		return reportError(stdout, stderr, false, err)
	}
	// The one root is trusted under the pack's own key id and publisher, so only the signature itself is judged.
	id, name := addons.PackSignerHint(data)
	keys := []plugin.TrustedKey{{KeyID: id, Name: name, PublicKey: base64.StdEncoding.EncodeToString(pub)}}
	m, signer, err := addons.VerifyPackFile(data, keys, nil)
	if err != nil {
		return reportError(stdout, stderr, false, newValidationError("%s: %v", pack, err))
	}
	_, _ = fmt.Fprintf(stdout, "ok: %s %s signed by %s (key id %s)\n", m.ID, m.Version, signer.Publisher, signer.KeyID)
	return exitOK
}

// refuseOpenKeyFile rejects a key file other users can access, since a leaked signing key cannot be recalled.
func refuseOpenKeyFile(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("read the key file: %w", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("the key file %s is accessible to other users (mode %04o), run chmod 600 on it", path, info.Mode().Perm())
	}
	return nil
}

func writeFileReplace(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pack-sign-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() //nolint:gosec // G703: temp file beside the output path the user passed
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { //nolint:gosec // pack files are public release assets
		return err
	}
	return os.Rename(tmp.Name(), path) //nolint:gosec // G703: output path the user passed on their own machine
}
