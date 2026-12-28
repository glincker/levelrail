package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/proxmox"
)

// runSystemProxmox implements "system proxmox".
func runSystemProxmox(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c95fbaba31a7
	label := "system proxmox"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	connect := fs.String("connect", "", "Proxmox URL to connect, such as https://pve:8006; the token secret is read from stdin")
	tokenID := fs.String("token-id", "", "API token id, user@realm!name")
	fingerprint := fs.String("fingerprint", "", "SHA-256 certificate fingerprint to trust")
	disconnect := fs.Bool("disconnect", false, "forget the connection")
	backups := fs.Bool("backups", false, "show the newest backup of every guest")
	backupNow := fs.Int("backup-now", 0, "start a backup of this VMID; needs --storage")
	storage := fs.String("storage", "", "Proxmox storage for --backup-now")
	yes := fs.Bool("yes", false, "with --backup-now, do not ask for confirmation")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system proxmox [flags]\n\nShows the VMs and containers of the connected Proxmox cluster.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if *disconnect {
		if err := client.DisconnectProxmox(ctx); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		st, err := client.GetProxmox(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, st, func() { _, _ = fmt.Fprintln(stdout, "disconnected") })
	}
	if *connect != "" {
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: read token secret: %w", label, err))
		}
		cfg := proxmox.Config{URL: *connect, TokenID: *tokenID, Secret: strings.TrimSpace(string(b)), Fingerprint: *fingerprint}
		if _, err := client.ConnectProxmox(ctx, cfg); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	if *backupNow > 0 {
		if err := confirmAction(stdinSource, stderr, fmt.Sprintf("Back up guest %d to %s now", *backupNow, *storage), *yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		task, err := client.ProxmoxBackupNow(ctx, *backupNow, *storage)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"task": task}, func() { _, _ = fmt.Fprintln(stdout, task) })
	}
	if *backups {
		res, err := client.ProxmoxBackups(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			for _, g := range res.Guests {
				last := "never"
				if g.LastGood != nil {
					last = g.LastGood.Format("2006-01-02 15:04")
				}
				_, _ = fmt.Fprintf(stdout, "%d %s %s %s %s\n", g.VMID, g.Name, g.State, last, g.LastError)
			}
		})
	}
	inv, err := client.ProxmoxInventory(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, inv, func() {
		for _, n := range inv.Nodes {
			_, _ = fmt.Fprintf(stdout, "node %s %s\n", n.Node, n.Status)
		}
		for _, g := range inv.Guests {
			_, _ = fmt.Fprintf(stdout, "  %d %s %s %s %s %s\n", g.VMID, g.Type, g.Name, g.Node, g.Status, g.ServerName)
		}
	})
}
