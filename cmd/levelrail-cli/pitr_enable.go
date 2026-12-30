package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

// Returns 400 for non-postgres engines, the only engine PITR supports.
func runPITREnable(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "pitr enable", `print {"status": "enabled"} as JSON to stdout on success and nothing else`, stderr)
	var baseCron, baseTarget string
	fs.StringVar(&baseCron, "base-backup-cron", "", "cron expression for base backups taken independently of the dump schedule (empty clears it)"+scheduleWordsHelp)
	fs.StringVar(&baseTarget, "base-backup-target", "", "backup target for scheduled base backups (default: the database backup target)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pitrEnableUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "pitr enable", "database name")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	baseCronSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "base-backup-cron" {
			baseCronSet = true
		}
	})
	words, werr := scheduleFromWords("base-backup-cron", &baseCron)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	var err error
	if baseCronSet {
		err = client.SetBaseBackupSchedule(context.Background(), name, baseCron, baseTarget)
	} else {
		err = client.EnablePITR(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("enable pitr for database %q: %w", name, err))
	}

	words.print(stderr, "")
	if baseCronSet && baseCron == "" {
		return writeResult(stdout, stderr, of, map[string]string{"status": "schedule cleared, PITR unchanged"}, func() {
			_, _ = fmt.Fprintf(stdout, "base backup schedule cleared, PITR unchanged for database %q\n", name)
		})
	}

	return writeResult(stdout, stderr, of, map[string]string{"status": "enabled"}, func() {
		_, _ = fmt.Fprintf(stdout, "point-in-time restore enabled for database %q; take a base backup with \"%s pitr base-backups trigger %s --target ID\"\n", name, prog, name)
	})
}

func pitrEnableUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s pitr enable <database> [flags]

Turns on continuous WAL archiving for <database> going forward. Only
recoverable by timestamp from this moment onward; nothing before it.

Flags:
  --base-backup-cron string    cron expression for base backups taken independently of the dump schedule (empty clears it)
  --base-backup-target string  backup target for scheduled base backups (default: the database backup target)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print a minimal JSON result to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
