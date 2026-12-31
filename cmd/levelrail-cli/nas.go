package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	nasAuthPasswordEnv = "APP_NAS_AUTH_PASSWORD" //nolint:gosec // an env var name, not a credential value
	nasPrivPasswordEnv = "APP_NAS_PRIV_PASSWORD" //nolint:gosec // an env var name, not a credential value
)

func runNAS(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, nasUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, nasUsage(prog))
		return exitOK
	case "list":
		return runNASList(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runNASSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "health":
		return runNASHealth(prog, args[1:], stdout, stderr, lookupEnv)
	case "history":
		return runNASHistory(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runNASDelete(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown nas subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, nasUsage(prog))
		return exitUsage
	}
}

func nasUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nas list [flags]                                        list NAS hosts monitored over SNMPv3
  %[1]s nas set <host> --username NAME [flags]                  add or update a host's SNMPv3 monitoring
  %[1]s nas health <host> [flags]                               read disk, volume and temperature health now
  %[1]s nas history <host> [--limit N] [flags]                  show scheduled health readings, newest first
  %[1]s nas delete <host> [flags]                               stop monitoring a host and drop its passwords

Passwords can come from %[2]s and %[3]s instead of flags.
Run "%[1]s nas <subcommand> -h" for a subcommand's own flags.
`, prog, nasAuthPasswordEnv, nasPrivPasswordEnv)
}

// parseNAS parses the shared API flags and any flags bind adds; wantHost takes the one positional argument.
func parseNAS(prog, sub string, args []string, wantHost bool, bind func(*flag.FlagSet), stderr io.Writer, lookupEnv func(string) (string, bool)) (client *apiclient.Client, host string, jsonOut bool, of outputFlags, code int, ok bool) {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nas "+sub, "print JSON to stdout and nothing else", stderr)
	if bind != nil {
		bind(fs)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return nil, "", jsonOut, of, code, false
	}
	if wantHost {
		if host, ok = requireOneArg(fs, stderr, prog, "nas "+sub, "host"); !ok {
			return nil, "", jsonOut, of, exitUsage, false
		}
	}
	return apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), host, jsonOut, of, exitOK, true
}

func renderNAS(stdout, stderr io.Writer, of outputFlags, data any, table func()) int {
	if err := renderResult(stdout, of.Format, of.Query, data, table); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runNASList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	client, _, jsonOut, of, code, ok := parseNAS(prog, "list", args, false, nil, stderr, lookupEnv)
	if !ok {
		return code
	}
	hosts, err := client.ListNASSNMP(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list nas hosts: %w", err))
	}
	return renderNAS(stdout, stderr, of, hosts, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "HOST\tPORT\tUSERNAME\tAUTH\tPRIVACY")
		for _, h := range hosts {
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%s\n", h.Host, h.Port, h.Username, h.AuthProtocol, h.PrivProtocol)
		}
		_ = tw.Flush()
	})
}

func runNASSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.SaveNASSNMPRequest
	var flags *flag.FlagSet
	client, host, jsonOut, of, code, ok := parseNAS(prog, "set", args, true, func(fs *flag.FlagSet) {
		flags = fs
		fs.StringVar(&req.Username, "username", "", "SNMPv3 user name (required)")
		fs.StringVar(&req.AuthProtocol, "auth-protocol", "sha", "sha, sha256 or sha512")
		fs.StringVar(&req.PrivProtocol, "priv-protocol", "aes", "aes or aes256")
		fs.StringVar(&req.AuthPassword, "auth-password", "", "authentication password (or "+nasAuthPasswordEnv+"), blank keeps the stored one")
		fs.StringVar(&req.PrivPassword, "priv-password", "", "privacy password (or "+nasPrivPasswordEnv+"), blank keeps the stored one")
		fs.IntVar(&req.Port, "port", 0, "SNMP UDP port (default 161)")
		fs.IntVar(&req.TimeoutSeconds, "timeout", 0, "seconds per request (0 uses the server default)")
		fs.IntVar(&req.Retries, "retries", 0, "retries per request (0 uses the server default)")
		fs.IntVar(&req.DiskTempWarnC, "disk-temp-warn", 0, "disk temperature warning in C (0 uses the server default)")
		fs.IntVar(&req.DiskTempCritC, "disk-temp-crit", 0, "disk temperature critical in C (0 uses the server default)")
		fs.IntVar(&req.VolumeWarnPercent, "volume-warn", 0, "volume use warning in percent (0 uses the server default)")
		fs.IntVar(&req.VolumeCritPercent, "volume-crit", 0, "volume use critical in percent (0 uses the server default)")
	}, stderr, lookupEnv)
	if !ok {
		return code
	}
	// The PUT replaces the settings, so keep the ones not passed. Blank passwords are kept by the server.
	if anyUnset(flags, "username", "auth-protocol", "priv-protocol", "port", "timeout", "retries", "disk-temp-warn", "disk-temp-crit", "volume-warn", "volume-crit") {
		stored, err := client.ListNASSNMP(context.Background())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read NAS settings: %w", err))
		}
		for _, cur := range stored {
			if !strings.EqualFold(cur.Host, host) {
				continue
			}
			authPassword, privPassword := req.AuthPassword, req.PrivPassword
			req, err = overlaySupplied(flags, apiclient.SaveNASSNMPRequest{NASSNMPSettings: cur}, req, map[string]string{"timeout": "timeout_seconds",
				"disk-temp-warn": "disk_temp_warn_c", "disk-temp-crit": "disk_temp_crit_c", "volume-warn": "volume_warn_percent", "volume-crit": "volume_crit_percent"})
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			req.AuthPassword, req.PrivPassword = authPassword, privPassword
		}
	}
	if req.Username == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--username is required"))
	}
	req.Host = host
	if req.AuthPassword == "" {
		req.AuthPassword, _ = lookupEnv(nasAuthPasswordEnv)
	}
	if req.PrivPassword == "" {
		req.PrivPassword, _ = lookupEnv(nasPrivPasswordEnv)
	}
	saved, err := client.SaveNASSNMP(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("save nas host %q: %w", host, err))
	}
	return renderNAS(stdout, stderr, of, saved, func() {
		_, _ = fmt.Fprintf(stdout, "monitoring %s as %s\n", saved.Host, saved.Username)
	})
}

func runNASHealth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	client, host, jsonOut, of, code, ok := parseNAS(prog, "health", args, true, nil, stderr, lookupEnv)
	if !ok {
		return code
	}
	h, err := client.GetNASHealth(context.Background(), host)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read nas health %q: %w", host, err))
	}
	return renderNAS(stdout, stderr, of, h, func() { printNASHealth(stdout, h) })
}

func printNASHealth(out io.Writer, h apiclient.NASHealth) {
	_, _ = fmt.Fprintf(out, "%s: %s  %s %s  %d C\n", h.Host, h.Status, h.System.Model, h.System.Version, h.System.TemperatureC)
	if !h.Reachable {
		_, _ = fmt.Fprintln(out, h.Message)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 4, 2, ' ', 0)
	for _, d := range h.Disks {
		_, _ = fmt.Fprintf(tw, "disk\t%s\t%s\t%s\t%d C\t%s\n", d.Name, d.Status, d.Health, d.TemperatureC, d.Level)
	}
	for _, v := range h.Volumes {
		_, _ = fmt.Fprintf(tw, "volume\t%s\t%s\t%d%% used\t\t%s\n", v.Name, v.Status, v.UsedPercent, v.Level)
	}
	_ = tw.Flush()
	for _, p := range h.Problems {
		_, _ = fmt.Fprintf(out, "problem: %s\n", p)
	}
}

func runNASHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var limit int
	client, host, jsonOut, of, code, ok := parseNAS(prog, "history", args, true, func(fs *flag.FlagSet) {
		fs.IntVar(&limit, "limit", 0, "number of readings (0 uses the server default)")
	}, stderr, lookupEnv)
	if !ok {
		return code
	}
	samples, err := client.GetNASHistory(context.Background(), host, limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read nas history %q: %w", host, err))
	}
	return renderNAS(stdout, stderr, of, samples, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "CHECKED\tSTATUS\tDISK TEMP\tVOLUME USE\tPROBLEMS")
		for _, s := range samples {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d C\t%d%%\t%s\n", s.CheckedAt, s.Status, s.MaxDiskTempC, s.MaxVolumeUsedPercent, strings.Join(s.Problems, "; "))
		}
		_ = tw.Flush()
	})
}

func runNASDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	client, host, jsonOut, of, code, ok := parseNAS(prog, "delete", args, true, nil, stderr, lookupEnv)
	if !ok {
		return code
	}
	if err := client.DeleteNASSNMP(context.Background(), host); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete nas host %q: %w", host, err))
	}
	return renderNAS(stdout, stderr, of, map[string]string{"deleted": host}, func() {
		_, _ = fmt.Fprintf(stdout, "stopped monitoring %s\n", host)
	})
}
