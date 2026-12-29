package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/glincker/levelrail/internal/apiclient"
)

const envDeviceCredential = "APP_DEVICE_CREDENTIAL" //nolint:gosec // variable name, not a credential

func runDeviceConfigs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9b2b0760a559
	usage := deviceConfigsUsage(prog)
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	sub := args[0]
	name := "device-configs " + sub
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the result as JSON to stdout", stderr)
	var req apiclient.DeviceConfigRequest
	var confirm, out string
	var hours, retain int
	fs.StringVar(&req.Name, "name", "", "source name")
	fs.StringVar(&req.Kind, "kind", "", "opnsense, mikrotik or openwrt")
	fs.StringVar(&req.Address, "address", "", "device host or host:port")
	fs.StringVar(&req.Username, "username", "", "user name or API key")
	fs.StringVar(&req.Credential, "credential", "", "password, API secret or SSH key")
	fs.StringVar(&req.Fingerprint, "fingerprint", "", "pinned SSH host key or TLS certificate fingerprint")
	fs.IntVar(&hours, "interval-hours", 24, "hours between exports, 0 for manual")
	fs.IntVar(&retain, "retain", 30, "versions to keep")
	fs.StringVar(&confirm, "confirm", "", "source name, required to delete")
	fs.StringVar(&out, "out", "", "file for download (default: stdout)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, deviceConfigsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want := map[string]int{"list": 0, "add": 0, "run": 1, "versions": 1, "diff": 2, "download": 2, "delete": 1}
	if n, known := want[sub]; !known || fs.NArg() != n {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if sub == "download" {
		if err := downloadDeviceConfig(ctx, client, fs.Arg(0), fs.Arg(1), out, stdout); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", name, err))
		}
		return exitOK
	}
	var (
		result any
		human  func()
		err    error
	)
	switch sub {
	case "list":
		var out []apiclient.DeviceConfigSource
		out, err = client.ListDeviceConfigs(ctx)
		result, human = out, func() {
			for _, s := range out {
				_, _ = fmt.Fprintf(stdout, "%s  %s  %s  %s  last run %s %s\n", s.ID, s.Name, s.Kind, s.Address, s.LastRunAt, s.LastError)
			}
		}
	case "add":
		if req.Credential == "" {
			req.Credential, _ = lookupEnv(envDeviceCredential)
		}
		req.IntervalHours, req.Retain = &hours, &retain
		var out apiclient.DeviceConfigSource
		out, err = client.CreateDeviceConfig(ctx, req)
		result, human = out, func() { _, _ = fmt.Fprintf(stdout, "added %q (%s)\n", out.Name, out.ID) }
	case "run":
		var changed bool
		changed, err = client.RunDeviceConfig(ctx, fs.Arg(0))
		result, human = map[string]bool{"changed": changed}, func() { _, _ = fmt.Fprintf(stdout, "exported, changed: %t\n", changed) }
	case "versions":
		var out []apiclient.DeviceConfigVersion
		out, err = client.ListDeviceConfigVersions(ctx, fs.Arg(0))
		result, human = out, func() {
			for _, v := range out {
				_, _ = fmt.Fprintf(stdout, "%s  %s  %d bytes\n", v.ID, v.CreatedAt, v.SizeBytes)
			}
		}
	case "diff":
		var out []apiclient.DeviceConfigLine
		out, err = client.DiffDeviceConfig(ctx, fs.Arg(0), fs.Arg(1))
		result, human = out, func() {
			for _, l := range out {
				_, _ = fmt.Fprintf(stdout, "%s %s\n", l.Op, l.Text)
			}
		}
	case "delete":
		if confirm == "" {
			err = errors.New("--confirm NAME is required")
		} else {
			err = client.DeleteDeviceConfig(ctx, fs.Arg(0), confirm)
		}
		result, human = map[string]bool{"ok": true}, func() { _, _ = fmt.Fprintln(stdout, "deleted") }
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, result, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// downloadDeviceConfig writes the export owner only, since it holds device passwords.
func downloadDeviceConfig(ctx context.Context, client *Client, id, version, out string, stdout io.Writer) (err error) {
	if out == "" {
		_, err = client.DownloadDeviceConfigVersionTo(ctx, id, version, stdout)
		return err
	}
	f, err := os.OpenFile(filepath.Clean(out), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, f.Close())
		if err != nil {
			_ = os.Remove(f.Name())
		}
	}()
	_, err = client.DownloadDeviceConfigVersionTo(ctx, id, version, f)
	return err
}

func deviceConfigsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s device-configs list
  %[1]s device-configs add --name NAME --kind opnsense|mikrotik|openwrt --address HOST --username USER
      [--credential SECRET] [--fingerprint HOSTKEY] [--interval-hours 24] [--retain 30]
  %[1]s device-configs run <id>
  %[1]s device-configs versions <id>
  %[1]s device-configs diff <id> <version>
  %[1]s device-configs download <id> <version> [--out FILE]
  %[1]s device-configs delete <id> --confirm NAME

The device password, API secret or SSH key is read from %[2]s or --credential.
`, prog, envDeviceCredential)
}
