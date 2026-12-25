package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/glincker/levelrail/internal/plugin"
)

const (
	pluginManifestFile  = "plugin.yaml"
	pluginSignatureFile = "plugin.sig"
	maxSignatureBytes   = 1 << 10
)

func pluginsDevUsage(prog string) string {
	// ref: 072782556cec
	return fmt.Sprintf(`Usage (all offline, no server and no login):
  %[1]s plugins dev init NAME --kind KIND [--dir DIR]     new folder with plugin.yaml, README.md and Dockerfile
  %[1]s plugins dev validate [FILE] [--json]              check a manifest with the server's rules
  %[1]s plugins dev keygen --out FILE                     new ed25519 key in a file only you can read
  %[1]s plugins dev sign FILE --key FILE [--out SIG]      sign a manifest and its pinned image digest
  %[1]s plugins dev verify FILE --public-key B64 [--signature SIG]
                                                          check a signature the way the server does
  %[1]s plugins dev index build|add|sign|verify           sign an index for your own source (run it for details)

KIND is notification_channel, dns_provider, panel_provider or cloud_provider.
Nothing is uploaded and no public index is hosted: you host your own files.
`, prog)
}

func runPluginsDev(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, pluginsDevUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, pluginsDevUsage(prog))
		return exitOK
	case "init":
		return runPluginsDevInit(prog, rest, stdout, stderr)
	case "validate":
		return runPluginsDevValidate(prog, rest, stdout, stderr)
	case "keygen":
		return runPluginsDevKeygen(prog, rest, stdout, stderr)
	case "sign":
		return runPluginsDevSign(prog, rest, stdout, stderr)
	case "verify":
		return runPluginsDevVerify(prog, rest, stdout, stderr)
	case "index":
		return runPluginsDevIndex(prog, rest, stdout, stderr)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown plugins dev subcommand %q\n\n%s", prog, args[0], pluginsDevUsage(prog))
	return exitUsage
}

// devCommand is the flag set every offline command shares: no token, no URL.
type devCommand struct {
	fs             *flag.FlagSet
	jsonOut        *bool
	output, query  *string
	usage          string
	stdout, stderr io.Writer
	prog           string
}

func newDevCommand(prog, label, usage string, stdout, stderr io.Writer) *devCommand {
	fs := flag.NewFlagSet(prog+" "+label, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	c := &devCommand{fs: fs, usage: usage, stdout: stdout, stderr: stderr, prog: prog}
	c.jsonOut = fs.Bool("json", false, "print the result as JSON")
	c.output, c.query = bindOutputQueryFlags(fs)
	return c
}

// parse reads flags around between minPos and maxPos positionals.
func (c *devCommand) parse(args []string, minPos, maxPos int) ([]string, outputFlags, bool, int) {
	var pos []string
	for {
		if err := c.fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, outputFlags{}, false, exitOK
			}
			return nil, outputFlags{}, false, exitUsage
		}
		args = c.fs.Args()
		if len(args) == 0 {
			break
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
	if len(pos) < minPos || len(pos) > maxPos {
		return nil, outputFlags{}, false, c.usageError("wrong number of arguments")
	}
	format, err := resolveOutputFormat(*c.jsonOut, *c.output)
	if err != nil {
		_, _ = fmt.Fprintf(c.stderr, "%s: %s\n", c.prog, err)
		return nil, outputFlags{}, false, exitValidation
	}
	*c.jsonOut = *c.jsonOut || format == outputJSON
	return pos, outputFlags{format, *c.query}, true, exitOK
}

func (c *devCommand) usageError(msg string) int {
	_, _ = fmt.Fprintf(c.stderr, "%s: %s\n\n%s", c.prog, msg, c.usage)
	return exitUsage
}

func (c *devCommand) fail(err error) int { return reportError(c.stdout, c.stderr, *c.jsonOut, err) }

func (c *devCommand) result(of outputFlags, v any, plain func()) int {
	return writeScheduledTaskResult(c.stdout, c.stderr, of, v, plain)
}

func readCappedFile(path string, limit int) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // a path the user passed on their own machine
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, limit)
	}
	return b, nil
}

// A key passed by mistake would be echoed by the YAML parser's error, so it is refused before parsing.
func readManifestFile(path string) ([]byte, error) {
	raw, err := readCappedFile(path, plugin.MaxManifestBytes)
	if err != nil {
		return nil, err
	}
	if decodesTo(raw, ed25519.SeedSize) {
		return nil, fmt.Errorf("%s looks like a key file, not a manifest", path)
	}
	return raw, nil
}

func decodesTo(b []byte, size int) bool {
	d, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	return err == nil && len(d) == size
}

// writeSignatureFile replaces an earlier signature and nothing else, so a slip cannot destroy a key or a manifest.
func writeSignatureFile(path, sig string) error {
	old, err := readCappedFile(path, maxSignatureBytes)
	if !errors.Is(err, os.ErrNotExist) && (err != nil || !decodesTo(old, ed25519.SignatureSize)) {
		return fmt.Errorf("%s exists and is not a signature file, choose another --out", path)
	}
	return writeFileReplace(path, []byte(sig+"\n"))
}

func writeNewFile(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // a path the user passed on their own machine
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// loadSigningKey warns when others can read the file, then loads it.
func loadSigningKey(path string, stderr io.Writer) (ed25519.PrivateKey, error) {
	if info, serr := os.Stat(path); serr == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		_, _ = fmt.Fprintf(stderr, "warning: the key file %s is accessible to other users (mode %04o), run chmod 600 on it\n", path, info.Mode().Perm())
	}
	return plugin.ReadKeyFile(path)
}

func pluginScaffold(name, kind string) map[string]string {
	hosts, extra := "[]", ""
	switch kind {
	case plugin.KindDNSProvider:
		hosts = "[api.example.com]"
	case plugin.KindCloudProvider:
		hosts = "[api.example.com]"
		extra = `contract_version: 1
credential_fields:
  - { name: api_token, label: API token, secret: true, required: true }
`
	case plugin.KindPanelProvider:
		extra = `contributes:
  panels:
    - id: overview
      title: Overview
      source: { id: overview, abilities: [read] }
      widgets:
        - { type: stat, title: Total, field: total }
`
	}
	manifest := fmt.Sprintf(`api_version: 1
name: %[1]s
version: 0.1.0
kind: %[2]s
publisher: Your name
description: Say in one sentence what this plugin does.
# Replace with the digest of your pushed image. All zeros cannot be signed.
image: registry.example.com/you/%[1]s@%[3]s
abilities: [read]
outbound_hosts: %[4]s
%[5]s`, name, kind, plugin.PlaceholderDigest, hosts, extra)
	dockerfile := `# Build the binary first: CGO_ENABLED=0 GOOS=linux go build -o plugin .
FROM alpine:3.20 AS certs
RUN apk add --no-cache ca-certificates

FROM scratch
COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY plugin /plugin
ENTRYPOINT ["/plugin"]
`
	readme := fmt.Sprintf(`# %[1]s

A %[2]s plugin. The program in the image serves gRPC on the unix socket named by
PLUGIN_SOCKET, as defined in proto/plugin/v1/plugin.proto. Read "Write a plugin" in
docs/plugins.md before you write it.

## Next steps

    levelrail-cli plugins dev validate plugin.yaml
    # build and push your image, then put its digest in plugin.yaml
    levelrail-cli plugins dev keygen --out ~/%[1]s-publisher.key
    levelrail-cli plugins dev sign plugin.yaml --key ~/%[1]s-publisher.key --out plugin.sig
    levelrail-cli plugins dev verify plugin.yaml --public-key PUBLIC_KEY

Keep the key file out of this folder and out of version control.
`, name, kind)
	return map[string]string{pluginManifestFile: manifest, "README.md": readme, "Dockerfile": dockerfile}
}

func runPluginsDevInit(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev init", pluginsDevUsage(prog), stdout, stderr)
	kind := c.fs.String("kind", "", "notification_channel, dns_provider, panel_provider or cloud_provider")
	dir := c.fs.String("dir", "", "folder to create the files in (default: NAME)")
	pos, of, ok, code := c.parse(args, 1, 1)
	if !ok {
		return code
	}
	if *kind == "" {
		return c.usageError("--kind is required")
	}
	name := pos[0]
	files := pluginScaffold(name, *kind)
	// The server's own parser vets the name and kind before anything is written.
	if _, err := plugin.ParseManifest([]byte(files[pluginManifestFile])); err != nil {
		return c.fail(err)
	}
	target := *dir
	if target == "" {
		target = name
	}
	names := []string{pluginManifestFile, "README.md", "Dockerfile"}
	for _, f := range names {
		if _, err := os.Lstat(filepath.Join(target, f)); !errors.Is(err, os.ErrNotExist) {
			return c.fail(fmt.Errorf("%s already exists, nothing was written: choose another folder with --dir", filepath.Join(target, f)))
		}
	}
	if err := os.MkdirAll(target, 0o750); err != nil {
		return c.fail(err)
	}
	written := make([]string, 0, len(names))
	for _, f := range names {
		path := filepath.Join(target, f)
		if err := writeNewFile(path, []byte(files[f]), 0o644); err != nil {
			return c.fail(err)
		}
		written = append(written, path)
	}
	return c.result(of, map[string]any{"name": name, "kind": *kind, "files": written}, func() {
		_, _ = fmt.Fprintf(stdout, "created %s\nNext: %s plugins dev validate %s\n", strings.Join(written, ", "), prog, filepath.Join(target, pluginManifestFile))
	})
}

func runPluginsDevValidate(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev validate", pluginsDevUsage(prog), stdout, stderr)
	pos, of, ok, code := c.parse(args, 0, 1)
	if !ok {
		return code
	}
	path := pluginManifestFile
	if len(pos) == 1 {
		path = pos[0]
	}
	raw, err := readManifestFile(path)
	if err != nil {
		return c.fail(err)
	}
	rep := plugin.CheckManifest(raw)
	code = c.result(of, rep, func() {
		for _, p := range rep.Problems {
			_, _ = fmt.Fprintf(stdout, "error   %s: %s\n        fix: %s\n", joinOrNone([]string{p.Field}), p.Message, p.Fix)
		}
		for _, p := range rep.Warnings {
			_, _ = fmt.Fprintf(stdout, "warning %s: %s\n        fix: %s\n", p.Field, p.Message, p.Fix)
		}
		if rep.Valid {
			_, _ = fmt.Fprintf(stdout, "%s is valid\n", path)
		}
	})
	if code == exitOK && !rep.Valid {
		return exitValidation
	}
	return code
}

type devKeyResult struct {
	PublicKey string `json:"public_key"`
	KeyID     string `json:"key_id"`
	KeyFile   string `json:"key_file"`
}

func runPluginsDevKeygen(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev keygen", pluginsDevUsage(prog), stdout, stderr)
	out := c.fs.String("out", "", "key file to create, never overwritten")
	_, of, ok, code := c.parse(args, 0, 0)
	if !ok {
		return code
	}
	if *out == "" {
		return c.usageError("--out is required")
	}
	pub, err := plugin.GenerateKeyFile(*out)
	if err != nil {
		return c.fail(err)
	}
	res := devKeyResult{PublicKey: base64.StdEncoding.EncodeToString(pub), KeyID: plugin.Fingerprint(pub), KeyFile: *out}
	return c.result(of, res, func() {
		_, _ = fmt.Fprintf(stdout, "public_key: %s\nkey_id:     %s\nThe private key is in %s. Keep it off shared machines and out of version control.\n", res.PublicKey, res.KeyID, res.KeyFile)
	})
}

type devSignResult struct {
	Name          string   `json:"name"`
	Version       string   `json:"version"`
	Digest        string   `json:"digest"`
	Abilities     []string `json:"abilities"`
	OutboundHosts []string `json:"outbound_hosts"`
	KeyID         string   `json:"key_id"`
	Signature     string   `json:"signature"`
}

func runPluginsDevSign(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev sign", pluginsDevUsage(prog), stdout, stderr)
	keyFile := c.fs.String("key", "", "publisher key file")
	out := c.fs.String("out", "", "file for the signature (stdout when empty)")
	pos, of, ok, code := c.parse(args, 1, 1)
	if !ok {
		return code
	}
	if *keyFile == "" {
		return c.usageError("--key is required")
	}
	raw, err := readManifestFile(pos[0])
	if err != nil {
		return c.fail(err)
	}
	man, err := plugin.ParseManifest(raw)
	if err != nil {
		return c.fail(fmt.Errorf("%w (run %s plugins dev validate %s)", err, prog, pos[0]))
	}
	if man.Digest() == plugin.PlaceholderDigest {
		return c.fail(errors.New("the image is not pinned: the digest is still the placeholder, push the image and put its digest in the manifest"))
	}
	priv, err := loadSigningKey(*keyFile, stderr)
	if err != nil {
		return c.fail(err)
	}
	res := devSignResult{Name: man.Name, Version: man.Version, Digest: man.Digest(), Abilities: man.Abilities, OutboundHosts: man.OutboundHosts}
	res.Signature = plugin.Sign(priv, raw, man.Digest())
	if pub, ok := priv.Public().(ed25519.PublicKey); ok {
		res.KeyID = plugin.Fingerprint(pub)
	}
	if *out != "" {
		if err := writeSignatureFile(*out, res.Signature); err != nil {
			return c.fail(err)
		}
	}
	return c.result(of, res, func() {
		_, _ = fmt.Fprintf(stderr, "signing %s %s\n  digest:    %s\n  abilities: %s\n  hosts:     %s\n  config hosts: %s\n  key id:    %s\n",
			res.Name, res.Version, res.Digest, joinOrNone(res.Abilities), joinOrNone(res.OutboundHosts), joinOrNone(man.OutboundHostsFromConfig), res.KeyID)
		if *out == "" {
			_, _ = fmt.Fprintln(stdout, res.Signature)
		} else {
			_, _ = fmt.Fprintf(stdout, "signature written to %s\n", *out)
		}
	})
}

func runPluginsDevVerify(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev verify", pluginsDevUsage(prog), stdout, stderr)
	pubFlag := c.fs.String("public-key", "", "publisher public key, base64")
	sigPath := c.fs.String("signature", "", "signature file (default: plugin.sig beside the manifest)")
	pos, of, ok, code := c.parse(args, 1, 1)
	if !ok {
		return code
	}
	if *pubFlag == "" {
		return c.usageError("--public-key is required")
	}
	if *sigPath == "" {
		*sigPath = filepath.Join(filepath.Dir(pos[0]), pluginSignatureFile)
	}
	pub, err := plugin.ParsePublicKey(*pubFlag)
	if err != nil {
		return c.fail(err)
	}
	raw, err := readManifestFile(pos[0])
	if err != nil {
		return c.fail(err)
	}
	sig, err := readCappedFile(*sigPath, maxSignatureBytes)
	if err != nil {
		return c.fail(err)
	}
	man, err := plugin.ParseManifest(raw)
	if err != nil {
		return c.fail(err)
	}
	keyID := plugin.Fingerprint(pub)
	trusted := []plugin.TrustedKey{{KeyID: keyID, PublicKey: *pubFlag}}
	if err := plugin.Verify(trusted, keyID, raw, man.Digest(), string(sig)); err != nil {
		return c.fail(err)
	}
	res := map[string]any{"verified": true, "name": man.Name, "version": man.Version, "digest": man.Digest(), "key_id": keyID}
	return c.result(of, res, func() {
		_, _ = fmt.Fprintf(stdout, "signature verifies: %s %s, %s, key %s\n", man.Name, man.Version, man.Digest(), keyID)
	})
}
