package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/receiptsig"
)

// runReceipts handles "receipts verify FILE [--key KEY]".
func runReceipts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: d0b09f5abca7
	if len(args) == 0 || args[0] != "verify" {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s receipts verify FILE [--key KEY]\n", prog)
		return exitUsage
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "receipts verify", "print the result as JSON", stderr)
	var keySrc string
	fs.StringVar(&keySrc, "key", "", "base64 Ed25519 public key, or a file holding it or the audit-anchor-key JSON (default: fetch from the server)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s receipts verify FILE [--key KEY] [flags]\n\nChecks a signed deploy receipt offline. Without --key the public key comes from the server.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	// The file comes first so flags can follow it; the flag package stops at a positional.
	rest, file := args[1:], ""
	if len(rest) > 0 && len(rest[0]) > 0 && rest[0][0] != '-' {
		file, rest = rest[0], rest[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if file == "" && fs.NArg() > 0 {
		file = fs.Arg(0)
	}
	if file == "" {
		_, _ = fmt.Fprintf(stderr, "%s: receipts verify needs a receipt file\n", prog)
		return exitUsage
	}
	raw, err := os.ReadFile(file) //nolint:gosec // the operator names their own receipt file
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read receipt: %w", err))
	}
	var rec receiptsig.Receipt
	if err := json.Unmarshal(raw, &rec); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("receipt is not valid JSON: %w", err))
	}
	var pub ed25519.PublicKey
	fetched := keySrc == ""
	if keySrc != "" {
		pub, err = readAnchorPublicKey(keySrc)
	} else {
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		k, kerr := client.AuditAnchorKey(context.Background())
		if kerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("no --key given and the server key is unavailable: %w", kerr))
		}
		pub, err = base64.StdEncoding.DecodeString(k.PublicKey)
		if err == nil && len(pub) != ed25519.PublicKeySize {
			err = errors.New("server returned a malformed public key")
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if verr := receiptsig.Verify(pub, rec); verr != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("receipt %s does not verify: %w", rec.DeployID, verr))
	}
	body, _ := receiptsig.SignedBody(rec)
	if jsonOut {
		_ = json.NewEncoder(stdout).Encode(map[string]any{"ok": true, "deploy_id": rec.DeployID, "key_id": rec.KeyID, "install_id": rec.InstallID,
			"signed_fields": strings.Split(string(body), "\n"), "unsigned_fields_checked": false, "key_trusted": !fetched})
		return exitOK
	}
	_, _ = fmt.Fprintf(stdout, "receipt %s verified\nkey id: %s\ninstall id: %s\nsigned fields:\n%s\nunsigned fields not checked\n", rec.DeployID, rec.KeyID, rec.InstallID, body)
	if fetched {
		_, _ = fmt.Fprintln(stdout, "key fetched from the server, not independently trusted; pin it with --key")
	}
	return exitOK
}
