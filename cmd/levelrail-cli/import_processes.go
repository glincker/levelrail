package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func importProcessesUsage(prog string) string {
	// ref: 84639496f8c4
	return fmt.Sprintf(`Usage:
  %[1]s import processes <user@host[:port]> --ssh-key FILE --fingerprint SHA256:... [flags]

Lists the PM2 and systemd apps on an old host: runtime, start command, port and
variable names. Values are never read out and nothing on the host changes.
A password can be set in %[2]s.
`, prog, envImportSSHPassword)
}

func runImportProcesses(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var keyFile, fingerprint string
	var insecure, allowPrivate, allowLoopback bool
	return runAPICmd(prog, apiCmd{label: "import processes", usage: importProcessesUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&keyFile, "ssh-key", "", "private key file (- for stdin)")
			fs.StringVar(&fingerprint, "fingerprint", "", "host key fingerprint of the old host")
			fs.BoolVar(&insecure, "insecure-host-key", false, "skip host key verification")
			fs.BoolVar(&allowPrivate, "allow-private", false, "the old host has a private address")
			fs.BoolVar(&allowLoopback, "allow-loopback", false, "the old host is this server")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			user, host, port, err := splitSSHTarget(pos[0], 0)
			if err != nil {
				return nil, nil, newValidationError("%v", err)
			}
			key, err := readSSHKey(keyFile, os.Stdin)
			if err != nil {
				return nil, nil, newValidationError("%v", err)
			}
			password, _ := lookupEnv(envImportSSHPassword)
			if key == "" && password == "" {
				return nil, nil, newValidationError("supply --ssh-key, or set %s", envImportSSHPassword)
			}
			if fingerprint == "" && !insecure {
				return nil, nil, newValidationError("--fingerprint is required, on the old host run: ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub")
			}
			passphrase, _ := lookupEnv(envImportSSHPassphrase)
			plan, err := c.DiscoverProcesses(ctx, apiclient.ProcessScanRequest{
				SSH: apiclient.AppImportSSH{Host: host, Port: port, User: user, PrivateKey: key, Passphrase: passphrase, Password: password,
					Fingerprint: strings.TrimSpace(fingerprint), InsecureHostKey: insecure},
				AllowPrivate: allowPrivate, AllowLoopback: allowLoopback,
			})
			if err != nil {
				return nil, nil, err
			}
			return plan, func(w io.Writer) {
				for _, p := range plan.Processes {
					_, _ = fmt.Fprintf(w, "%s (%s, %s) port %d\n  %s\n", p.Name, p.Manager, p.Runtime, p.Port, p.Command)
					if len(p.EnvNames) > 0 {
						_, _ = fmt.Fprintln(w, "  variables:", strings.Join(p.EnvNames, " "))
					}
				}
				for _, n := range plan.Notes {
					_, _ = fmt.Fprintln(w, "note:", n)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
