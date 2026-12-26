package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Unlike create, omitted credentials keep the stored ones; given together they rotate them.
func runBackupTargetsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets update", "print the updated backup target as JSON to stdout and nothing else", stderr)
	var name, provider, endpoint, region, bucket, accessKeyID, secretAccessKey string
	var clearCABundle bool
	var hostKey, privateKeyFile, passphrase, useConnection string
	fs.StringVar(&hostKey, "host-key", "", "pinned SSH host key (sftp; required for sftp targets, changing it needs new credentials)")
	fs.StringVar(&privateKeyFile, "private-key-file", "", "new SSH private key file (sftp, with --access-key-id)")
	fs.StringVar(&passphrase, "private-key-passphrase", "", "passphrase of the new private key (sftp)")
	fs.StringVar(&name, "name", "", "display name for the backup target (required)")
	fs.StringVar(&provider, "provider", "", "provider: aws, r2, custom or azure (required)")
	fs.StringVar(&endpoint, "endpoint", "", "S3-compatible endpoint URL (required for r2 and custom, aws resolves its own default)")
	fs.StringVar(&region, "region", "", "bucket region")
	fs.StringVar(&bucket, "bucket", "", "bucket name (required)")
	fs.StringVar(&accessKeyID, "access-key-id", "", "new access key id; set together with --secret-access-key to rotate credentials, omit to keep the existing ones")
	fs.StringVar(&secretAccessKey, "secret-access-key", "", "new secret access key; set together with --access-key-id to rotate credentials, omit to keep the existing ones")
	fs.StringVar(&useConnection, "use-connection", "", "switch to the key of this saved connection (its ref) and drop the stored one")
	fs.BoolVar(&clearCABundle, "clear-ca-bundle", false, "drop the stored custom CA bundle of a WebDAV target")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupTargetsUpdateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "backup-targets update", "backup target id")
	if !ok {
		return exitUsage
	}

	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	if bucket == "" && provider != "sftp" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--bucket is required"))
	}
	if useConnection != "" {
		if accessKeyID != "" || secretAccessKey != "" || privateKeyFile != "" || passphrase != "" || clearCABundle {
			return reportError(stdout, stderr, jsonOut, newValidationError("--use-connection cannot be combined with key flags: the key comes from the connection"))
		}
		if provider != "aws" && provider != "r2" && provider != "custom" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--use-connection works with the aws, r2 and custom providers only"))
		}
	}
	if provider == "sftp" {
		if hostKey == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--host-key is required for sftp"))
		}
	} else if (accessKeyID == "") != (secretAccessKey == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--access-key-id and --secret-access-key must be set together to rotate credentials"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The PUT replaces the location; stored values carry over only for S3 style providers.
	s3Style := provider == "aws" || provider == "r2" || provider == "custom"
	if s3Style && (!flagWasSet(fs, "endpoint") || !flagWasSet(fs, "region")) {
		stored, gerr := client.GetBackupTarget(context.Background(), id)
		if gerr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read backup target %q: %w", id, gerr))
		}
		if stored.Provider == provider {
			if !flagWasSet(fs, "endpoint") {
				endpoint = stored.Endpoint
			}
			if !flagWasSet(fs, "region") {
				region = stored.Region
			}
		}
	}
	if useConnection != "" {
		updated, err := client.UpdateBackupTargetFromConnection(context.Background(), id, apiclient.ConnectionBackupTargetUpdate{
			Name: name, Provider: provider, Endpoint: endpoint, Region: region, Bucket: bucket, UseConnection: useConnection,
		})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("update backup target %q: %w", id, err))
		}
		for _, warning := range updated.Warnings {
			if warning == "full_account_key" {
				_, _ = fmt.Fprintln(stderr, "warning: this connection's key reaches every bucket in the account, not only this one")
			}
		}
		if err := renderResult(stdout, of.Format, of.Query, updated, func() {
			_, _ = fmt.Fprintf(stdout, "backup target %q (id %s) updated, using the key of %s\n", updated.Name, updated.ID, useConnection)
			printRecoverHint(stdout, prog, updated.ID)
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}

	privateKey := ""
	if privateKeyFile != "" {
		raw, rerr := os.ReadFile(privateKeyFile) //nolint:gosec // operator chosen key path
		if rerr != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("read --private-key-file: %v", rerr))
		}
		privateKey = string(raw)
	}

	updated, err := client.UpdateBackupTarget(context.Background(), id, updateBackupTargetRequest{
		Name: name, Provider: provider, Endpoint: endpoint, Region: region, Bucket: bucket,
		AccessKeyID: accessKeyID, SecretAccessKey: secretAccessKey, ClearCABundle: clearCABundle,
		PrivateKey: privateKey, PrivateKeyPassphrase: passphrase, HostKey: hostKey,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("update backup target %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		_, _ = fmt.Fprintf(stdout, "backup target %q (id %s) updated\n", updated.Name, updated.ID)
		printRecoverHint(stdout, prog, updated.ID)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printRecoverHint(out io.Writer, prog, id string) {
	_, _ = fmt.Fprintf(out, "to rerun backups that failed on it: %s backup-targets recover %s\n", prog, id)
}

func backupTargetsUpdateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets update <id> --name NAME --provider PROVIDER --bucket BUCKET [flags]

Updates a backup target's name/provider/endpoint/region/bucket. Add
--access-key-id and --secret-access-key together to rotate its stored
credentials in the same call; omit both to leave them unchanged.
--use-connection takes the key from a saved connection instead and drops the
target's own key (aws, r2 and custom only).

Flags:
  --name string                  display name for the backup target (required)
  --provider string               provider: aws, r2, custom or azure (required)
  --endpoint string               S3-compatible endpoint URL (required for r2 and custom)
  --region string                 bucket region
  --bucket string                 bucket name (required)
  --access-key-id string          new access key id, set together with --secret-access-key to rotate
  --secret-access-key string      new secret access key, set together with --access-key-id to rotate
  --use-connection string         take the key from this saved connection (its ref), not with key flags
  --host-key string               pinned SSH host key (sftp, required)
  --private-key-file string       new SSH private key file (sftp, with --access-key-id)
  --private-key-passphrase string passphrase of the new private key (sftp)
  --clear-ca-bundle               drop the stored custom CA bundle of a WebDAV target
  --token string                 API token (default: %[2]s env var, then the credentials file)
  --api-url string               control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string               named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                            print the updated backup target as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
