package main

import (
	"fmt"
	"io"
)

func runBackupTargets(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, backupTargetsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, backupTargetsUsage(prog))
		return exitOK
	case "list":
		return runBackupTargetsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runBackupTargetsGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "create":
		return runBackupTargetsCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "check":
		return runBackupTargetsCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "forecast":
		return runBackupTargetsForecast(prog, args[1:], stdout, stderr, lookupEnv)
	case "connect-drive":
		return runBackupTargetsConnectDrive(prog, args[1:], stdout, stderr, lookupEnv)
	case "update":
		return runBackupTargetsUpdate(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runBackupTargetsDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "move":
		return runBackupTargetsMove(prog, args[1:], stdout, stderr, lookupEnv)
	case "test":
		return runBackupTargetsTest(prog, args[1:], stdout, stderr, lookupEnv)
	case "probe":
		return runBackupTargetsProbe(prog, args[1:], stdout, stderr, lookupEnv)
	case "recover":
		return runBackupTargetsRecover(prog, args[1:], stdout, stderr, lookupEnv)
	case "scan-host-key":
		return runBackupTargetsScanHostKey(prog, args[1:], stdout, stderr, lookupEnv)
	case "incremental":
		return runBackupTargetsIncremental(prog, args[1:], stdout, stderr, lookupEnv)
	case "peer":
		return runBackupTargetsPeer(prog, args[1:], stdout, stderr, lookupEnv)
	case "drill":
		return runBackupTargetsDrill(prog, args[1:], stdout, stderr, lookupEnv)
	case "storage":
		return runBackupTargetsStorage(prog, args[1:], stdout, stderr, lookupEnv)
	case "clean":
		return runBackupTargetsClean(prog, args[1:], stdout, stderr, lookupEnv)
	case "retention-plan":
		return runBackupTargetsRetentionPlan(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown backup-targets subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, backupTargetsUsage(prog))
		return exitUsage
	}
}

func backupTargetsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets list [flags]                                                              list connected backup targets
  %[1]s backup-targets get <id> [flags]                                                           show one backup target
  %[1]s backup-targets create --name NAME --provider PROVIDER --bucket BUCKET --access-key-id ID --secret-access-key KEY [flags]   connect a new backup target
  %[1]s backup-targets check [--provider PROVIDER --bucket BUCKET ...]                            test a destination before saving it (create's flags)
  %[1]s backup-targets connect-drive --provider gdrive|dropbox|onedrive --name NAME --client-id ID [flags]  sign in to a cloud drive and connect it
  %[1]s backup-targets update <id> --name NAME --provider PROVIDER --bucket BUCKET [flags]        update a backup target, optionally rotating its credentials
  %[1]s backup-targets delete <id> [flags]                                                        disconnect a backup target
  %[1]s backup-targets move <old> <new> [--dry-run] [--yes] [--backup-now] [flags]             point every schedule at another target
  %[1]s backup-targets test <id> [flags]                                                          probe a target's bucket over its stored credentials, without uploading or deleting anything
  %[1]s backup-targets probe <id|name> [flags]                                                    show a target's health, latency and free space
  %[1]s backup-targets recover <id> [--dry-run] [flags]                                          test a target, then rerun the backups that failed on it
  %[1]s backup-targets scan-host-key --endpoint HOST[:PORT] [flags]                              show the SSH host key an SFTP server offers, to verify and pin (sends no credentials)
  %[1]s backup-targets incremental <id> [--off] [flags]                                           turn encrypted, deduplicated volume backups on or off
  %[1]s backup-targets drill <id> [flags]                                                         write a sample object, restore it and compare, then clean up
  %[1]s backup-targets storage <id> [flags]                                                       what uses the space on a target and what was left behind
  %[1]s backup-targets clean <id> [--yes --confirm NAME] [flags]                                  preview, then repeat deletes that failed before
  %[1]s backup-targets forecast <id> [--keep N] [--capacity-gb N]                                growth and estimated monthly price
  %[1]s backup-targets retention-plan <id> --keep N [--days N] [flags]                            preview what a shorter retention would free
  %[1]s backup-targets peer code [--url URL] [flags]                                              on the receiving server: create a single use pairing code
  %[1]s backup-targets peer add --name NAME --code CODE [flags]                                   on the sending server: pair and add the other server as a target
  %[1]s backup-targets peer list [flags]                                                          servers allowed to store backups here
  %[1]s backup-targets peer revoke <id> [flags]                                                   stop accepting backups from a server

Valid --provider values: aws, r2, custom, azure, local, webdav, sftp, share. --endpoint is required for r2 and custom (aws resolves its own default endpoint per region).

Run "%[1]s backup-targets <subcommand> -h" for a subcommand's own flags.
`, prog)
}
