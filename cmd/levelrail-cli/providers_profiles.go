package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

const profileFileMaxBytes = 64 << 20

func providersProfilesUsage(prog string) string {
	// ref: 320a542e6d4f
	return fmt.Sprintf(`Usage:
  %[1]s providers profiles list [--json]
  %[1]s providers profiles show NAME|ID
  %[1]s providers profiles create NAME --host H [--port N] [--user U] [--host-key SHA256:...] [--provider ssh|hostinger|oracle|aws] [--account ID] [--machine ID] [--credential NAME] [--label k=v]
  %[1]s providers profiles update NAME|ID [--name N] [--host H] [--port N] [--user U] [--host-key SHA256:...] [--provider P] [--account ID] [--machine ID] [--credential NAME] [--label k=v]
  %[1]s providers profiles rm NAME|ID
  %[1]s providers profiles export [--out FILE] [--names a,b]       signed bundle, no secrets
  %[1]s providers profiles export --sealed --out FILE              passphrase bundle that also carries named credentials (passphrase and password typed at prompts)
  %[1]s providers profiles import FILE [--overwrite] [--trust KEY-ID] [--label L]   verify the signature and import (a sealed file asks for its passphrase)
  %[1]s providers profiles trust KEY-ID --public-key BASE64 [--label L]
  %[1]s providers profiles untrust KEY-ID
  %[1]s providers profiles trusted                                  keys this install accepts

A bundle never holds a secret value. Passphrases are never flags or environment variables.
`, prog)
}

// profileRef resolves a name or id to an id through the list.
func profileRef(ctx context.Context, c *apiclient.Client, ref string) (string, error) {
	var rows []cloudRow
	if err := c.ListConnectionProfiles(ctx, &rows); err != nil {
		return "", err
	}
	for _, r := range rows {
		if r["id"] == ref || r["name"] == ref {
			id, _ := r["id"].(string)
			return id, nil
		}
	}
	return "", newValidationError("no connection profile named %q", ref)
}

func runProviderProfiles(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, providersProfilesUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	ctx := context.Background()
	cols := []string{"NAME", "PROVIDER", "HOST", "PORT", "CREDENTIAL", "HELD BY"}
	keys := []string{"name", "provider", "host", "port", "credentialName", "heldBy"}
	switch args[0] {
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stdout, providersProfilesUsage(prog))
		return exitOK
	case "list":
		return cloudCall(prog, "providers profiles list", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
			var rows []cloudRow
			err := c.ListConnectionProfiles(ctx, &rows)
			return rows, func() { printCloudTable(stdout, cols, rows, keys...) }, err
		})
	case "show":
		return cloudCall(prog, "providers profiles show", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 {
				return nil, nil, newValidationError("a profile name or ID is required")
			}
			id, err := profileRef(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			var out cloudRow
			err = c.GetConnectionProfile(ctx, id, &out)
			return out, func() { printCloudTable(stdout, cols, []cloudRow{out}, keys...) }, err
		})
	case "create":
		return runProfileCreate(prog, rest, stdout, stderr, lookupEnv, cols, keys)
	case "rm":
		return cloudCall(prog, "providers profiles rm", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 {
				return nil, nil, newValidationError("a profile name or ID is required")
			}
			id, err := profileRef(ctx, c, pos[0])
			if err != nil {
				return nil, nil, err
			}
			if err := c.DeleteConnectionProfile(ctx, id); err != nil {
				return nil, nil, err
			}
			_, _ = fmt.Fprintf(stdout, "%s: removed\n", pos[0])
			return nil, nil, nil
		})
	case "update":
		return runProfileUpdate(prog, rest, stdout, stderr, lookupEnv, cols, keys)
	case "export":
		return runProfileExport(prog, rest, stdout, stderr, lookupEnv)
	case "import":
		return runProfileImport(prog, rest, stdout, stderr, lookupEnv)
	case "trust":
		var pub, label string
		setup := func(fs *flag.FlagSet) {
			fs.StringVar(&pub, "public-key", "", "base64 public key of the other install, as its bundle or key page shows it")
			fs.StringVar(&label, "label", "", "name for this key")
		}
		return cloudCall(prog, "providers profiles trust", rest, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 || pub == "" {
				return nil, nil, newValidationError("usage: providers profiles trust KEY-ID --public-key BASE64")
			}
			var out cloudRow
			err := c.AddTrustedInstance(ctx, cloudRow{"keyId": pos[0], "publicKey": pub, "label": label}, &out)
			return out, func() {
				printCloudTable(stdout, []string{"KEY ID", "FINGERPRINT", "LABEL"}, []cloudRow{out}, "keyId", "fingerprint", "label")
			}, err
		})
	case "untrust":
		return cloudCall(prog, "providers profiles untrust", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 {
				return nil, nil, newValidationError("a key ID is required")
			}
			if err := c.RemoveTrustedInstance(ctx, pos[0]); err != nil {
				return nil, nil, err
			}
			_, _ = fmt.Fprintf(stdout, "%s: no longer trusted\n", pos[0])
			return nil, nil, nil
		})
	case "trusted":
		return cloudCall(prog, "providers profiles trusted", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
			var out struct {
				Self    cloudRow   `json:"self"`
				Trusted []cloudRow `json:"trusted"`
			}
			err := c.ListTrustedInstances(ctx, &out)
			return out, func() {
				rows := out.Trusted
				if out.Self != nil {
					rows = append([]cloudRow{out.Self}, rows...)
				}
				printCloudTable(stdout, []string{"KEY ID", "FINGERPRINT", "LABEL"}, rows, "keyId", "fingerprint", "label")
			}, err
		})
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown providers profiles subcommand %q\n\n%s", prog, verb, providersProfilesUsage(prog))
	return exitUsage
}

func runProfileCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), cols, keys []string) int {
	var host, user, hostKey, provider, account, machine, credential string
	var port int
	var labels profileLabelFlag
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&host, "host", "", "host name or address")
		fs.IntVar(&port, "port", 0, "SSH port (default 22)")
		fs.StringVar(&user, "user", "", "SSH account name")
		fs.StringVar(&hostKey, "host-key", "", "pinned host key fingerprint, SHA256:...")
		fs.StringVar(&provider, "provider", "ssh", "ssh, hostinger, oracle or aws")
		fs.StringVar(&account, "account", "", "provider account ID")
		fs.StringVar(&machine, "machine", "", "machine ID at the provider")
		fs.StringVar(&credential, "credential", "", "name of the stored credential, never a value")
		fs.Var(&labels, "label", "k=v label, repeatable")
	}
	return cloudCall(prog, "providers profiles create", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 1 {
			return nil, nil, newValidationError("a profile name is required")
		}
		lm := map[string]string{}
		for _, l := range labels {
			k, v, ok := strings.Cut(l, "=")
			if !ok || k == "" {
				return nil, nil, newValidationError("a label must look like key=value")
			}
			lm[k] = v
		}
		body := cloudRow{"name": pos[0], "provider": provider, "labels": lm}
		for k, v := range map[string]string{"host": host, "user": user, "hostKeyFingerprint": hostKey, "accountId": account, "machineId": machine, "credentialName": credential} {
			if v != "" {
				body[k] = v
			}
		}
		if port != 0 {
			body["port"] = port
		}
		var out cloudRow
		err := c.CreateConnectionProfile(context.Background(), body, &out)
		return out, func() { printCloudTable(stdout, cols, []cloudRow{out}, keys...) }, err
	})
}

func runProfileUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), cols, keys []string) int {
	fields := []struct{ flag, key, help string }{
		{"name", "name", "new profile name"},
		{"host", "host", "host name or address"},
		{"user", "user", "SSH account name"},
		{"host-key", "hostKeyFingerprint", "pinned host key fingerprint (asks for your password)"},
		{"provider", "provider", "ssh, hostinger, oracle or aws"},
		{"account", "accountId", "provider account ID"},
		{"machine", "machineId", "machine ID at the provider"},
		{"credential", "credentialName", "name of the stored credential, never a value"},
	}
	body := cloudRow{}
	var labels profileLabelFlag
	setup := func(fs *flag.FlagSet) {
		for _, f := range fields {
			key := f.key
			fs.Func(f.flag, f.help, func(v string) error { body[key] = v; return nil })
		}
		fs.Func("port", "SSH port", func(v string) error {
			n, err := strconv.Atoi(v)
			body["port"] = n
			return err
		})
		fs.Var(&labels, "label", "k=v label, repeatable; replaces all labels")
	}
	return cloudCall(prog, "providers profiles update", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 1 {
			return nil, nil, newValidationError("a profile name or ID is required")
		}
		if len(labels) > 0 {
			lm := map[string]string{}
			for _, l := range labels {
				k, v, ok := strings.Cut(l, "=")
				if !ok || k == "" {
					return nil, nil, newValidationError("a label must look like key=value")
				}
				lm[k] = v
			}
			body["labels"] = lm
		}
		if len(body) == 0 {
			return nil, nil, newValidationError("give at least one field to change")
		}
		ctx := context.Background()
		id, err := profileRef(ctx, c, pos[0])
		if err != nil {
			return nil, nil, err
		}
		send := func(p *apiclient.StepUpProof) (cloudRow, error) {
			if p != nil {
				body["step_up"] = p
			}
			var out cloudRow
			err := c.UpdateConnectionProfile(ctx, id, body, &out)
			return out, err
		}
		var out cloudRow
		if _, hostKeyChange := body["hostKeyFingerprint"]; hostKeyChange {
			out, err = withStepUp(stderr, send)
		} else {
			out, err = send(nil)
		}
		return out, func() { printCloudTable(stdout, cols, []cloudRow{out}, keys...) }, err
	})
}

type profileLabelFlag []string

func (m *profileLabelFlag) String() string     { return strings.Join(*m, ",") }
func (m *profileLabelFlag) Set(v string) error { *m = append(*m, v); return nil }

// readSecretLine reads one line without echo from a terminal; a pipe is not accepted so a passphrase never sits in a script.
func readSecretLine(stderr io.Writer, label string) (string, error) {
	if f, ok := providerStdin.(*os.File); ok && !term.IsTerminal(int(f.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
		line, err := bufio.NewReader(io.LimitReader(providerStdin, providerTokenMaxBytes)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", errors.New("could not read the passphrase from stdin")
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	return promptHidden(stderr, label)
}

func runProfileExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var sealed bool
	var outFile, names string
	setup := func(fs *flag.FlagSet) {
		fs.BoolVar(&sealed, "sealed", false, "encrypt with a passphrase and carry the named credentials (needs your password)")
		fs.StringVar(&outFile, "out", "", "write to this file instead of standard output")
		fs.StringVar(&names, "names", "", "comma separated profile names, default all")
	}
	return cloudCall(prog, "providers profiles export", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
		ctx := context.Background()
		var data []byte
		if sealed {
			if outFile == "" {
				return nil, nil, newValidationError("a sealed export needs --out FILE")
			}
			pass, err := readSecretLine(stderr, "Passphrase: ")
			if err != nil {
				return nil, nil, err
			}
			body := func(p *apiclient.StepUpProof) (map[string]any, error) {
				var out map[string]any
				req := cloudRow{"passphrase": pass, "step_up": p}
				if names != "" {
					req["names"] = strings.Split(names, ",")
				}
				err := c.ExportSealedConnectionProfiles(ctx, req, &out)
				return out, err
			}
			out, err := withStepUp(stderr, body)
			if err != nil {
				return nil, nil, err
			}
			s, _ := out["sealed"].(string)
			data = []byte(s)
		} else {
			var raw json.RawMessage
			if err := c.ExportConnectionProfiles(ctx, names, &raw); err != nil {
				return nil, nil, err
			}
			data = raw
		}
		if outFile == "" {
			_, _ = stdout.Write(append(data, '\n'))
			return nil, nil, nil
		}
		if err := os.WriteFile(outFile, data, 0o600); err != nil { //nolint:gosec // the operator names the output file
			return nil, nil, fmt.Errorf("write %s: %w", outFile, err)
		}
		_, _ = fmt.Fprintf(stdout, "wrote %s\n", outFile)
		return nil, nil, nil
	})
}

func runProfileImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var overwrite bool
	var trust, label string
	setup := func(fs *flag.FlagSet) {
		fs.BoolVar(&overwrite, "overwrite", false, "replace profiles that already exist by name")
		fs.StringVar(&trust, "trust", "", "key ID of the signer to trust, after checking it with the other install")
		fs.StringVar(&label, "label", "", "name for a newly trusted key")
	}
	return cloudCall(prog, "providers profiles import", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 1 {
			return nil, nil, newValidationError("a bundle file is required")
		}
		f, err := os.Open(pos[0]) //nolint:gosec // the operator names the bundle file
		if err != nil {
			return nil, nil, fmt.Errorf("open %s: %w", pos[0], err)
		}
		defer func() { _ = f.Close() }()
		data, err := io.ReadAll(io.LimitReader(f, profileFileMaxBytes))
		if err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", pos[0], err)
		}
		req := cloudRow{"overwrite": overwrite, "trustKeyId": trust, "label": label}
		if strings.HasPrefix(strings.TrimSpace(string(data)), "-----BEGIN AGE") {
			pass, perr := readSecretLine(stderr, "Passphrase: ")
			if perr != nil {
				return nil, nil, perr
			}
			req["sealed"], req["passphrase"] = string(data), pass
		} else {
			req["bundle"] = json.RawMessage(data)
		}
		var out cloudRow
		err = c.ImportConnectionProfiles(context.Background(), req, &out)
		return out, func() {
			sig, _ := out["signature"].(map[string]any)
			_, _ = fmt.Fprintf(stdout, "signature: %v (key %v, fingerprint %v)\n", sig["status"], sig["keyId"], sig["fingerprint"])
			if imported, _ := out["imported"].(bool); !imported {
				_, _ = fmt.Fprintf(stdout, "not imported: check the fingerprint with the other install, then run again with --trust %v\n", sig["keyId"])
				return
			}
			_, _ = fmt.Fprintf(stdout, "created %v, updated %v, skipped %v, credentials stored %v\n", out["created"], out["updated"], out["skipped"], out["secretsStored"])
		}, err
	})
}
