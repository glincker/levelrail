package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/plugin"
)

func pluginsDevIndexUsage(prog string) string {
	// ref: 9eb2980b5348
	return fmt.Sprintf(`Usage (all offline):
  %[1]s plugins dev index build --out DRAFT               new empty draft, never overwritten
  %[1]s plugins dev index add DRAFT --manifest FILE --signature SIG --public-key B64 --manifest-url URL
                       [--publisher-name N] [--name N] [--summary S] [--icon KEY] [--category C ...] [--changelog S] [--min-version V]
                                                          add or replace one signed plugin in the draft
  %[1]s plugins dev index sign DRAFT --key ROOTKEY --out index.json [--sequence N]
                                                          sign the draft with your index root key
  %[1]s plugins dev index verify FILE --public-key B64    check a signed index the way the server does

This signs an index for your own source. Levelrail hosts no index: serve index.json and
each manifest from your own https web server, then add it with
  %[1]s plugins marketplace sources add --url URL --root-key B64
`, prog)
}

func runPluginsDevIndex(prog string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, pluginsDevIndexUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, pluginsDevIndexUsage(prog))
		return exitOK
	case "build":
		return runPluginsDevIndexBuild(prog, rest, stdout, stderr)
	case "add":
		return runPluginsDevIndexAdd(prog, rest, stdout, stderr)
	case "sign":
		return runPluginsDevIndexSign(prog, rest, stdout, stderr)
	case "verify":
		return runPluginsDevIndexVerify(prog, rest, stdout, stderr)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown plugins dev index subcommand %q\n\n%s", prog, args[0], pluginsDevIndexUsage(prog))
	return exitUsage
}

func encodeDraft(idx plugin.Index) ([]byte, error) {
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, err
	}
	if len(b) > plugin.MaxIndexBytes {
		return nil, plugin.ErrIndexTooLarge
	}
	return append(b, '\n'), nil
}

func readDraft(path string) (plugin.Index, error) {
	raw, err := readCappedFile(path, plugin.MaxIndexBytes)
	if err != nil {
		return plugin.Index{}, err
	}
	var idx plugin.Index
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&idx); err != nil {
		return plugin.Index{}, fmt.Errorf("%s is not an index draft (create one with plugins dev index build): %w", path, err)
	}
	return idx, nil
}

func runPluginsDevIndexBuild(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev index build", pluginsDevIndexUsage(prog), stdout, stderr)
	out := c.fs.String("out", "", "draft file to create")
	_, of, ok, code := c.parse(args, 0, 0)
	if !ok {
		return code
	}
	if *out == "" {
		return c.usageError("--out is required")
	}
	b, err := encodeDraft(plugin.Index{Version: 1, PublisherKeys: []plugin.IndexKey{}, Plugins: []plugin.Entry{}})
	if err != nil {
		return c.fail(err)
	}
	if err := writeNewFile(*out, b, 0o644); err != nil {
		return c.fail(err)
	}
	return c.result(of, map[string]any{"draft": *out}, func() {
		_, _ = fmt.Fprintf(stdout, "created %s\nNext: %s plugins dev index add %s --manifest plugin.yaml ...\n", *out, prog, *out)
	})
}

func runPluginsDevIndexAdd(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev index add", pluginsDevIndexUsage(prog), stdout, stderr)
	manifest := c.fs.String("manifest", "", "signed manifest")
	sigPath := c.fs.String("signature", "", "signature file from plugins dev sign")
	pubFlag := c.fs.String("public-key", "", "publisher public key, base64")
	url := c.fs.String("manifest-url", "", "https URL you will serve the manifest from")
	pubName := c.fs.String("publisher-name", "", "name shown for the publisher key (default: the manifest publisher)")
	name := c.fs.String("name", "", "display name")
	summary := c.fs.String("summary", "", "one line summary")
	icon := c.fs.String("icon", "", "brand icon key")
	changelog := c.fs.String("changelog", "", "what changed")
	minVersion := c.fs.String("min-version", "", "oldest control plane version")
	var categories repeatedFlag
	c.fs.Var(&categories, "category", "category, repeatable")
	pos, of, ok, code := c.parse(args, 1, 1)
	if !ok {
		return code
	}
	if *manifest == "" || *sigPath == "" || *pubFlag == "" || *url == "" {
		return c.usageError("--manifest, --signature, --public-key and --manifest-url are required")
	}
	idx, err := readDraft(pos[0])
	if err != nil {
		return c.fail(err)
	}
	raw, err := readManifestFile(*manifest)
	if err != nil {
		return c.fail(err)
	}
	sig, err := readCappedFile(*sigPath, maxSignatureBytes)
	if err != nil {
		return c.fail(err)
	}
	pub, err := plugin.ParsePublicKey(*pubFlag)
	if err != nil {
		return c.fail(err)
	}
	e, err := plugin.BuildEntry(raw, *url, strings.TrimSpace(string(sig)), pub, plugin.Entry{
		Name: *name, Summary: *summary, Icon: *icon, Changelog: *changelog, MinVersion: *minVersion, Categories: categories,
	})
	if err != nil {
		return c.fail(err)
	}
	if e.Digest == plugin.PlaceholderDigest {
		return c.fail(errors.New("the image is not pinned: the digest is still the placeholder"))
	}
	label := *pubName
	if label == "" {
		label = e.Publisher
	}
	if err := idx.Put(e, plugin.NewIndexKey(pub, label)); err != nil {
		return c.fail(err)
	}
	b, err := encodeDraft(idx)
	if err != nil {
		return c.fail(err)
	}
	if err := writeFileReplace(pos[0], b); err != nil {
		return c.fail(err)
	}
	return c.result(of, e, func() {
		_, _ = fmt.Fprintf(stdout, "added %s %s to %s (%d plugin(s))\n", e.ID, e.Version, pos[0], len(idx.Plugins))
	})
}

type devIndexResult struct {
	File        string   `json:"file"`
	Sequence    int64    `json:"sequence"`
	GeneratedAt string   `json:"generated_at"`
	Plugins     []string `json:"plugins"`
}

func devIndexSummary(file string, idx plugin.Index) devIndexResult {
	res := devIndexResult{File: file, Sequence: idx.Sequence, GeneratedAt: idx.GeneratedAt, Plugins: []string{}}
	for _, e := range idx.Plugins {
		res.Plugins = append(res.Plugins, fmt.Sprintf("%s %s %s abilities=%s hosts=%s", e.ID, e.Version, e.Digest, joinOrNone(e.Abilities), joinOrNone(e.OutboundHosts)))
	}
	return res
}

func printDevIndex(out io.Writer, verb string, res devIndexResult) {
	_, _ = fmt.Fprintf(out, "%s %s: sequence %d, generated %s\n", verb, res.File, res.Sequence, res.GeneratedAt)
	for _, p := range res.Plugins {
		_, _ = fmt.Fprintf(out, "  %s\n", p)
	}
}

// nextSequence follows the last index this root key signed at path, so a republish is never refused as a replay.
func nextSequence(path string, root ed25519.PublicKey, asked int64) (int64, error) {
	raw, err := readCappedFile(path, plugin.MaxIndexBytes)
	if errors.Is(err, os.ErrNotExist) {
		if asked == 0 {
			return 1, nil
		}
		return asked, nil
	}
	if err != nil {
		return 0, err
	}
	prev, _, err := plugin.ParseIndex(raw, root)
	if err != nil {
		return 0, fmt.Errorf("%s exists but is not an index signed by this key, choose another --out: %w", path, err)
	}
	if asked == 0 {
		return prev.Sequence + 1, nil
	}
	if asked <= prev.Sequence {
		return 0, fmt.Errorf("--sequence %d is not higher than the %d already in %s, control planes refuse that as a replay", asked, prev.Sequence, path)
	}
	return asked, nil
}

func runPluginsDevIndexSign(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev index sign", pluginsDevIndexUsage(prog), stdout, stderr)
	keyFile := c.fs.String("key", "", "index root key file")
	out := c.fs.String("out", "", "signed index to write")
	sequence := c.fs.Int64("sequence", 0, "must be higher than the last published (default: previous plus 1)")
	pos, of, ok, code := c.parse(args, 1, 1)
	if !ok {
		return code
	}
	if *keyFile == "" || *out == "" {
		return c.usageError("--key and --out are required")
	}
	if *sequence < 0 {
		return c.usageError("--sequence must be positive")
	}
	idx, err := readDraft(pos[0])
	if err != nil {
		return c.fail(err)
	}
	priv, err := loadSigningKey(*keyFile, stderr)
	if err != nil {
		return c.fail(err)
	}
	root, isKey := priv.Public().(ed25519.PublicKey)
	if !isKey {
		return c.fail(errors.New("the key file is not an ed25519 key"))
	}
	if idx.Sequence, err = nextSequence(*out, root, *sequence); err != nil {
		return c.fail(err)
	}
	idx.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
	signed, err := plugin.SignIndex(priv, idx)
	if err != nil {
		return c.fail(err)
	}
	if len(signed)+1 > plugin.MaxIndexBytes {
		return c.fail(plugin.ErrIndexTooLarge)
	}
	if err := writeFileReplace(*out, append(signed, '\n')); err != nil {
		return c.fail(err)
	}
	res := devIndexSummary(*out, idx)
	return c.result(of, res, func() { printDevIndex(stdout, "signed", res) })
}

func runPluginsDevIndexVerify(prog string, args []string, stdout, stderr io.Writer) int {
	c := newDevCommand(prog, "plugins dev index verify", pluginsDevIndexUsage(prog), stdout, stderr)
	pubFlag := c.fs.String("public-key", "", "index root public key, base64")
	pos, of, ok, code := c.parse(args, 1, 1)
	if !ok {
		return code
	}
	if *pubFlag == "" {
		return c.usageError("--public-key is required")
	}
	root, err := plugin.ParsePublicKey(*pubFlag)
	if err != nil {
		return c.fail(err)
	}
	raw, err := readCappedFile(pos[0], plugin.MaxIndexBytes)
	if err != nil {
		return c.fail(err)
	}
	idx, _, err := plugin.ParseIndex(raw, root)
	if err != nil {
		return c.fail(err)
	}
	res := devIndexSummary(pos[0], idx)
	return c.result(of, res, func() { printDevIndex(stdout, "verified", res) })
}
