package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
)

func settingsSSHKeysUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s settings ssh-keys list [flags]
  %[1]s settings ssh-keys add --name NAME (--key PUBLIC_KEY | --key-file PATH) [flags]
  %[1]s settings ssh-keys rm <id> [flags]

Account SSH public keys. Only the public half is stored; paste a line in authorized_keys format.
`, prog)
}

func runSettingsSSHKeys(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, settingsSSHKeysUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, settingsSSHKeysUsage(prog))
		return exitOK
	case "list":
		return runListCommand(prog, args[1:], stdout, stderr, lookupEnv, listCommandParams[[]accountSSHKey]{
			cmdLabel:  "settings ssh-keys list",
			jsonUsage: "print the keys as JSON to stdout and nothing else",
			usageText: fmt.Sprintf("Usage:\n  %s settings ssh-keys list [flags]\n\nFlags:\n", prog),
			fetch: func(c *Client, ctx context.Context) ([]accountSSHKey, error) {
				return c.ListSSHKeys(ctx)
			},
			errVerb: "list ssh keys",
			print:   printSSHKeysHuman,
		})
	case "add":
		return runSettingsSSHKeysAdd(prog, args[1:], stdout, stderr, lookupEnv)
	case "rm":
		return runSettingsSSHKeysRm(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown settings ssh-keys subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, settingsSSHKeysUsage(prog))
		return exitUsage
	}
}

func runSettingsSSHKeysAdd(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings ssh-keys add", "print the stored key as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, settingsSSHKeysUsage(prog)) }
	name := fs.String("name", "", "display name for the key")
	key := fs.String("key", "", "public key, one authorized_keys line")
	keyFile := fs.String("key-file", "", "path to a public key file such as ~/.ssh/id_ed25519.pub")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if strings.TrimSpace(*name) == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if (*key == "") == (*keyFile == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("pass exactly one of --key or --key-file"))
	}
	pub := *key
	if *keyFile != "" {
		b, err := os.ReadFile(*keyFile) //nolint:gosec // operator-chosen local file
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("read key file: %v", err))
		}
		pub = string(b)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.AddSSHKey(context.Background(), strings.TrimSpace(*name), pub)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("add ssh key: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "ssh key %q added (%s)\n", res.Name, res.Fingerprint)
	})
}

func runSettingsSSHKeysRm(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "settings ssh-keys rm", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s settings ssh-keys rm <id> [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "settings ssh-keys rm", "key id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.DeleteSSHKey(context.Background(), id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove ssh key %q: %w", id, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "ssh key %q removed\n", id)
	})
}

func printSSHKeysHuman(out io.Writer, keys []accountSSHKey) {
	if len(keys) == 0 {
		_, _ = fmt.Fprintln(out, "no ssh keys")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tTYPE\tFINGERPRINT")
	for _, k := range keys {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", k.ID, k.Name, k.KeyType, k.Fingerprint)
	}
	_ = tw.Flush()
}
