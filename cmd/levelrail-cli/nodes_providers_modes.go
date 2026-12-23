package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// builtinProviderNames are the providers with fixed connect forms, everything else is a plugin.
var builtinProviderNames = map[string]bool{
	"hetzner": true, "digitalocean": true, "vultr": true, "linode": true, "hostinger": true,
	"aws": true, "azure": true, "gcp": true, "oracle": true, "custom": true,
}

// readPluginSecretField is a seam for tests, the production read never echoes the value.
var readPluginSecretField = func(stderr io.Writer, label string) (string, error) {
	return readNodeProviderProtectedValue(stderr, label+": ", label)
}

// readPluginPlainField reads one non secret value from a terminal prompt or a piped line.
var readPluginPlainField = func(stderr io.Writer, label string) (string, error) {
	_, _ = fmt.Fprint(stderr, label+": ")
	line, err := nodeProviderStdinReader.ReadString('\n')
	if err != nil && line == "" {
		return "", newValidationError("read %s: %v", label, err)
	}
	return strings.TrimSpace(line), nil
}

// pickProviderMode mirrors the server rule: the named mode, else the only or the recommended one.
func pickProviderMode(modes []apiclient.NodeProviderCredentialMode, id string) (apiclient.NodeProviderCredentialMode, bool) {
	// ref: 4b6f377a8b7b
	for _, m := range modes {
		if id != "" && m.ID == id {
			return m, true
		}
	}
	if id != "" {
		return apiclient.NodeProviderCredentialMode{}, false
	}
	if len(modes) == 1 {
		return modes[0], true
	}
	for _, m := range modes {
		if m.Recommended {
			return m, true
		}
	}
	return apiclient.NodeProviderCredentialMode{}, false
}

func providerModeIDs(modes []apiclient.NodeProviderCredentialMode) string {
	ids := make([]string, 0, len(modes))
	for _, m := range modes {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ", ")
}

// readFieldFile reads a JSON object of field values from a file or stdin (-), never from argv.
func readFieldFile(path string, stdin io.Reader) (map[string]string, error) {
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(path) //nolint:gosec // the operator names their own credential file
	}
	if err != nil {
		return nil, newValidationError("read --field-file: %v", err)
	}
	out := map[string]string{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, newValidationError("--field-file must be a JSON object of string values")
	}
	return out, nil
}

// collectModeFields takes the file values, then prompts for each required field still missing.
func collectModeFields(mode apiclient.NodeProviderCredentialMode, fromFile map[string]string, stderr io.Writer) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range fromFile {
		out[k] = v
	}
	for _, f := range mode.Fields {
		if strings.TrimSpace(out[f.Name]) != "" || !f.Required {
			continue
		}
		label := f.Label
		if label == "" {
			label = f.Name
		}
		read := readPluginPlainField
		if f.Secret {
			read = readPluginSecretField
		}
		v, err := read(stderr, label)
		if err != nil {
			return nil, err
		}
		out[f.Name] = v
	}
	return out, nil
}

type pluginConnectArgs struct {
	provider, mode, fieldFile, label, location, notes string
	verify                                            bool
}

// connectPluginProvider connects a provider plugin with one of its credential modes.
func connectPluginProvider(client *Client, a pluginConnectArgs, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	ctx := context.Background()
	list, err := client.ListNodeProviders(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list node providers: %w", err))
	}
	var entry *nodeProviderResource
	for i := range list {
		if list[i].Provider == a.provider {
			entry = &list[i]
		}
	}
	if entry == nil || len(entry.CredentialModes) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("%q is not a provider plugin with credential modes, install it first", a.provider))
	}
	mode, ok := pickProviderMode(entry.CredentialModes, a.mode)
	if !ok {
		return reportError(stdout, stderr, jsonOut, newValidationError("choose --mode from: %s", providerModeIDs(entry.CredentialModes)))
	}
	var fromFile map[string]string
	if a.fieldFile != "" {
		if fromFile, err = readFieldFile(a.fieldFile, os.Stdin); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	creds, err := collectModeFields(mode, fromFile, stderr)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	updated, err := client.SetNodeProviderCredential(ctx, setNodeProviderCredentialRequest{
		Provider: a.provider, Method: "plugin", Mode: mode.ID, Credentials: creds, Verify: a.verify,
		Label: a.label, Location: a.location, Notes: a.notes,
	})
	if err != nil {
		if mode.DocsURL != "" {
			_, _ = fmt.Fprintf(stderr, "See %s for how to create this credential.\n", mode.DocsURL)
		}
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("connect provider %q with mode %q: %w", a.provider, mode.ID, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		_, _ = fmt.Fprintf(stdout, "provider %q connected with mode %q\n", updated.Provider, mode.ID)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runNodesProvidersModes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers modes", "print the modes as a JSON array to stdout and nothing else", stderr)
	var provider string
	fs.StringVar(&provider, "provider", "", "the provider plugin id (or pass it as the first argument)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes providers modes <provider> [flags]\n\nLists the ways a provider plugin can be connected, with each mode's fields and docs link.\n\nFlags:\n  --provider string   the provider plugin id (or pass it as the first argument)\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		provider = fs.Arg(0)
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("a provider id is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	list, err := client.ListNodeProviders(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list node providers: %w", err))
	}
	for _, p := range list {
		if p.Provider != provider {
			continue
		}
		modes := p.CredentialModes
		if modes == nil {
			modes = []apiclient.NodeProviderCredentialMode{}
		}
		if err := renderResult(stdout, of.Format, of.Query, modes, func() { printProviderModes(stdout, p) }); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	return reportError(stdout, stderr, jsonOut, newValidationError("unknown provider %q", provider))
}

func printProviderModes(out io.Writer, p nodeProviderResource) {
	if len(p.CredentialModes) == 0 {
		_, _ = fmt.Fprintf(out, "%s has a fixed connect form, no credential modes\n", p.Provider)
		return
	}
	for _, m := range p.CredentialModes {
		tag := ""
		if m.Recommended {
			tag = " (recommended)"
		}
		if m.ID == p.CredentialMode {
			tag += " (connected)"
		}
		_, _ = fmt.Fprintf(out, "%s%s: %s\n", m.ID, tag, m.Label)
		if m.Summary != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", m.Summary)
		}
		if m.DocsURL != "" {
			_, _ = fmt.Fprintf(out, "  docs: %s\n", m.DocsURL)
		}
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		for _, f := range m.Fields {
			kind := "text"
			if f.Secret {
				kind = "secret"
			}
			req := "optional"
			if f.Required {
				req = "required"
			}
			_, _ = fmt.Fprintf(tw, "  - %s\t%s\t%s\t%s\n", f.Name, kind, req, f.Hint)
		}
		_ = tw.Flush()
	}
}
