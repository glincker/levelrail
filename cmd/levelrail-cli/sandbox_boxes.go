package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func sandboxHubUsage(prog string) string {
	// ref: cb1ce95aee10
	return fmt.Sprintf(`Usage (Beta):
  %[1]s sandbox account add [--name NAME] [--key-file FILE|-]   check an InstaBox API key and store it
  %[1]s sandbox account list
  %[1]s sandbox account remove ID                              delete the stored key
  %[1]s sandbox template list ACCOUNT                          what the plan can create from
  %[1]s sandbox box list ACCOUNT
  %[1]s sandbox box create ACCOUNT [--name NAME] [--template ID[@VERSION] | --snapshot ID] [--ttl SECONDS] [--confirm SNAPSHOT]
  %[1]s sandbox box fork ACCOUNT BOX [--name NAME] [--ttl SECONDS] [--confirm BOX]
  %[1]s sandbox snapshot save ACCOUNT BOX NAME [--confirm BOX]
  %[1]s sandbox snapshot list ACCOUNT
  %[1]s sandbox snapshot delete ACCOUNT SNAPSHOT --confirm SNAPSHOT
  %[1]s sandbox box pause ACCOUNT BOX [--confirm BOX]
  %[1]s sandbox box resume ACCOUNT BOX [--confirm BOX]
  %[1]s sandbox box logs ACCOUNT BOX [--tail LINES] [--confirm BOX]
  %[1]s sandbox box exec ACCOUNT BOX COMMAND [--timeout SECONDS] [--confirm BOX]
  %[1]s sandbox box run ACCOUNT COMMAND [--template ID[@VERSION]] [--ttl SECONDS] [--timeout SECONDS] [--keep]
  %[1]s sandbox box expose ACCOUNT BOX PORT [--public] [--confirm BOX]
  %[1]s sandbox box unexpose ACCOUNT BOX PORT [--confirm BOX]
  %[1]s sandbox box delete ACCOUNT BOX [--confirm BOX]

Root only. Without --key-file the key is asked for on a terminal, or read from stdin.
Every box is deleted when its lifetime ends. Ports are private unless --public is given.
--confirm is needed only for a box that was not created by this control plane, to delete a snapshot, and
to create from a snapshot whose source box is gone or was not created here.
exec and run exit with the command's own exit code, 124 when it timed out.
run creates a box, runs the command in it and deletes the box unless --keep is given.
A snapshot and a fork copy the disks, not memory or running programs.
Sandboxes of your own apps are the separate "sandboxes" command.
`, prog)
}

func runSandboxHub(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "account":
			return dispatchSub(prog, "sandbox account", sandboxHubUsage, sandboxAccountCommands(stderr), args[1:], stdout, stderr, lookupEnv)
		case "template":
			return dispatchSub(prog, "sandbox template", sandboxHubUsage, sandboxTemplateCommands(), args[1:], stdout, stderr, lookupEnv)
		case "snapshot":
			return dispatchSub(prog, "sandbox snapshot", sandboxHubUsage, sandboxSnapshotCommands(), args[1:], stdout, stderr, lookupEnv)
		case "box":
			remote := exitOK
			code := dispatchSub(prog, "sandbox box", sandboxHubUsage, sandboxBoxCommands(prog, stderr, &remote), args[1:], stdout, stderr, lookupEnv)
			if code == exitOK {
				return remote
			}
			return code
		case "-h", "--help", "help":
			_, _ = fmt.Fprint(stdout, sandboxHubUsage(prog))
			return exitOK
		}
	}
	_, _ = fmt.Fprint(stderr, sandboxHubUsage(prog))
	return exitUsage
}

// readSandboxKey takes the key from a file, stdin or a hidden prompt, never from an argument.
func readSandboxKey(keyFile string, stderr io.Writer) (string, error) {
	var raw string
	var err error
	switch {
	case keyFile != "" && keyFile != "-":
		raw, err = readSecretFileOrStdin(keyFile)
	case lockStdinIsTTY(stdinSource):
		raw, err = promptHidden(stderr, "InstaBox API key: ")
	default:
		var data []byte
		data, err = io.ReadAll(io.LimitReader(stdinSource, 4<<10))
		raw = string(data)
	}
	if err != nil {
		return "", fmt.Errorf("read the API key: %w", err)
	}
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", newValidationError("no API key was given")
	}
	return raw, nil
}

type sandboxAccountPlan struct {
	apiclient.SandboxAccount
	Plan      *apiclient.SandboxPlan `json:"plan,omitempty"`
	PlanError string                 `json:"plan_error,omitempty"`
}

type sandboxAccountPlans struct {
	Accounts []sandboxAccountPlan `json:"accounts"`
}

func writeSandboxAccounts(w io.Writer, out sandboxAccountPlans) {
	if len(out.Accounts) == 0 {
		_, _ = fmt.Fprintln(w, "no sandbox account is connected")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tPROVIDER\tLOGIN")
	for _, a := range out.Accounts {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", a.ID, a.Name, a.Provider, orDash(a.Login))
	}
	_ = tw.Flush()
	for _, a := range out.Accounts {
		p := a.Plan
		if p == nil {
			_, _ = fmt.Fprintf(termWriter(w), "\n%s: plan not available: %s\n", a.Name, a.PlanError)
			continue
		}
		_, _ = fmt.Fprintf(termWriter(w), "\n%s: %s plan, %d of %d boxes, each up to %d vCPUs, %d MiB memory, %d GiB disk\n",
			a.Name, orDash(p.Tier), p.BoxesInUse, p.MaxBoxes, p.MaxBoxVCPUs, p.MaxBoxMemMiB, p.MaxBoxDiskGiB)
		_, _ = fmt.Fprintf(termWriter(w), "  cost $%.2f, credits $%.2f, remaining $%.2f, starts %d of %d, period ends %s\n",
			p.CostUSD, p.CreditsUSD, p.RemainingUSD, p.StartsUsed, p.StartsIncluded, orDash(p.PeriodEnd))
		if p.CardRequired {
			_, _ = fmt.Fprintf(termWriter(w), "  a card is required: %s\n", p.BillingURL)
		} else {
			_, _ = fmt.Fprintf(termWriter(w), "  billing: %s\n", p.BillingURL)
		}
	}
}

func sandboxAccountCommands(stderr io.Writer) map[string]apiCmd {
	var name, keyFile string
	return map[string]apiCmd{
		"list": {label: "sandbox account list", usage: sandboxHubUsage,
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				accounts, err := c.ListSandboxAccounts(ctx)
				if err != nil {
					return nil, nil, err
				}
				out := sandboxAccountPlans{Accounts: make([]sandboxAccountPlan, 0, len(accounts.Accounts))}
				for _, a := range accounts.Accounts {
					row := sandboxAccountPlan{SandboxAccount: a}
					if p, err := c.GetSandboxPlan(ctx, a.ID); err != nil {
						row.PlanError = err.Error()
					} else {
						row.Plan = &p
					}
					out.Accounts = append(out.Accounts, row)
				}
				return out, func(w io.Writer) { writeSandboxAccounts(w, out) }, nil
			}},
		"add": {label: "sandbox account add", usage: sandboxHubUsage,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&name, "name", "instabox", "name for the account")
				fs.StringVar(&keyFile, "key-file", "", "file holding the API key, or - for stdin")
			},
			run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
				key, err := readSandboxKey(keyFile, stderr)
				if err != nil {
					return nil, nil, err
				}
				out, err := c.AddSandboxAccount(ctx, name, "instabox", key)
				return out, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "connected %s (%s)\n", out.Name, out.ID) }, err
			}},
		"remove": {label: "sandbox account remove", usage: sandboxHubUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.RemoveSandboxAccount(ctx, pos[0])
				return map[string]string{"removed": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "removed %s\n", pos[0]) }, err
			}},
	}
}

// remoteExit maps a box command's result to this process's exit code.
func remoteExit(res apiclient.SandboxExecResult) int {
	switch {
	case res.ExitCode < 0 || res.ExitCode > 255:
		return 1
	case res.TimedOut && res.ExitCode == 0:
		return 124
	}
	return res.ExitCode
}

func writeSandboxExec(w io.Writer, res apiclient.SandboxExecResult) {
	out := res.Stdout + res.Stderr
	if stdoutIsTerminal(w) {
		out = safeLogText(out)
	}
	_, _ = fmt.Fprint(w, out)
	_, _ = fmt.Fprintf(w, "exit code %d (timed out: %t, output cut: %t)\n", res.ExitCode, res.TimedOut, res.Truncated)
}

// sandboxBoxCommands stores the exit code of a command run in a box in remote.
func sandboxBoxCommands(prog string, stderr io.Writer, remote *int) map[string]apiCmd {
	var name, confirm, template, snapshot string
	var ttl, timeout, tail int
	var public bool
	confirmFlag := func(fs *flag.FlagSet) {
		fs.StringVar(&confirm, "confirm", "", "the box id, to act on a box not created here")
	}
	return map[string]apiCmd{
		"list": {label: "sandbox box list", usage: sandboxHubUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.ListSandboxBoxes(ctx, pos[0])
				return out, func(w io.Writer) {
					tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
					_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATE\tOURS\tTIME LEFT")
					now := time.Now()
					for _, b := range out.Boxes {
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\n", b.ID, orDash(b.Name), b.State, b.Managed, orDash(sandboxTimeLeft(b.DeleteAt, now)))
					}
					_ = tw.Flush()
					_, _ = fmt.Fprintf(w, "limit on boxes created here: %d\n", out.Limit)
				}, err
			}},
		"create": {label: "sandbox box create", usage: sandboxHubUsage, args: 1,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&name, "name", "", "name for the box")
				fs.StringVar(&template, "template", "", "template as ID or ID@VERSION; the provider default when empty")
				fs.StringVar(&snapshot, "snapshot", "", "snapshot id to start from, instead of a template")
				fs.IntVar(&ttl, "ttl", 0, "seconds until the box is deleted, 60 to 86400; the server default when 0")
				fs.StringVar(&confirm, "confirm", "", "the snapshot id, to start from a snapshot not known to come from a box created here")
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				if template != "" && snapshot != "" {
					return nil, nil, newValidationError("give --template or --snapshot, not both")
				}
				var b apiclient.SandboxBox
				var err error
				if snapshot != "" {
					b, err = c.CreateSandboxBoxFromConfirmedSnapshot(ctx, pos[0], name, snapshot, ttl, confirm)
				} else {
					b, err = c.CreateSandboxBox(ctx, pos[0], name, template, ttl)
				}
				noteSandboxBoxMaybeCreated(stderr, prog, pos[0], err)
				return b, func(w io.Writer) {
					_, _ = fmt.Fprintf(termWriter(w), "created %s (%s), deletes at %s\n", b.ID, b.State, orDash(b.DeleteAt))
				}, err
			}},
		"fork": {label: "sandbox box fork", usage: sandboxHubUsage, args: 2,
			setup: func(fs *flag.FlagSet) {
				fs.StringVar(&name, "name", "", "name for the new box")
				fs.IntVar(&ttl, "ttl", 0, "seconds until the new box is deleted, 60 to 86400; the server default when 0")
				confirmFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				b, err := c.ForkSandboxBox(ctx, pos[0], pos[1], name, ttl, confirm)
				noteSandboxBoxMaybeCreated(stderr, prog, pos[0], err)
				return b, func(w io.Writer) {
					_, _ = fmt.Fprintf(termWriter(w), "forked %s into %s (%s), deletes at %s\n", pos[1], b.ID, b.State, orDash(b.DeleteAt))
				}, err
			}},
		"exec": {label: "sandbox box exec", usage: sandboxHubUsage, args: 3,
			setup: func(fs *flag.FlagSet) {
				fs.IntVar(&timeout, "timeout", 0, "seconds, 1 to 600")
				confirmFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				res, err := c.ExecSandboxBox(ctx, pos[0], pos[1], pos[2], timeout, confirm)
				if err == nil {
					*remote = remoteExit(res)
				}
				return res, func(w io.Writer) { writeSandboxExec(w, res) }, err
			}},
		"run": sandboxBoxRunCommand(prog, stderr, remote),
		"expose": {label: "sandbox box expose", usage: sandboxHubUsage, args: 3,
			setup: func(fs *flag.FlagSet) {
				fs.BoolVar(&public, "public", false, "anyone with the URL can reach the port")
				confirmFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				port, err := strconv.Atoi(pos[2])
				if err != nil {
					return nil, nil, newValidationError("PORT must be a number, got %q", pos[2])
				}
				access := "private"
				if public {
					access = "public"
				}
				p, err := c.ExposeSandboxPort(ctx, pos[0], pos[1], port, access, confirm)
				return p, func(w io.Writer) {
					_, _ = fmt.Fprintf(termWriter(w), "%s (%s)\n", p.URL, p.Access)
					if p.TokenURL != "" {
						_, _ = fmt.Fprintf(termWriter(w), "open with access: %s\n", p.TokenURL)
					}
				}, err
			}},
		"unexpose": {label: "sandbox box unexpose", usage: sandboxHubUsage, args: 3, setup: confirmFlag,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				port, err := strconv.Atoi(pos[2])
				if err != nil {
					return nil, nil, newValidationError("PORT must be a number, got %q", pos[2])
				}
				err = c.CloseSandboxPort(ctx, pos[0], pos[1], port, confirm)
				return map[string]string{"closed": pos[2]}, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "closed port %d on %s\n", port, pos[1]) }, err
			}},
		"pause": {label: "sandbox box pause", usage: sandboxHubUsage, args: 2, setup: confirmFlag,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				b, err := c.PauseSandboxBox(ctx, pos[0], pos[1], confirm)
				return b, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "%s is %s\n", pos[1], b.State) }, err
			}},
		"resume": {label: "sandbox box resume", usage: sandboxHubUsage, args: 2, setup: confirmFlag,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				b, err := c.ResumeSandboxBox(ctx, pos[0], pos[1], confirm)
				return b, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "%s is %s\n", pos[1], b.State) }, err
			}},
		"logs": {label: "sandbox box logs", usage: sandboxHubUsage, args: 2,
			setup: func(fs *flag.FlagSet) {
				fs.IntVar(&tail, "tail", 0, "console lines, 1 to 5000; 200 when 0")
				confirmFlag(fs)
			},
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				l, err := c.GetSandboxBoxLogs(ctx, pos[0], pos[1], tail, confirm)
				return l, func(w io.Writer) {
					out := l.Console
					if stdoutIsTerminal(w) {
						out = safeLogText(out)
					}
					_, _ = fmt.Fprint(w, out)
					if l.ConsoleUnavailable != "" {
						_, _ = fmt.Fprintf(termWriter(w), "console not available: %s\n", l.ConsoleUnavailable)
					}
				}, err
			}},
		"delete": {label: "sandbox box delete", usage: sandboxHubUsage, args: 2, setup: confirmFlag,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteSandboxBox(ctx, pos[0], pos[1], confirm)
				return map[string]string{"deleted": pos[1]}, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "deleted %s\n", pos[1]) }, err
			}},
	}
}

func sandboxSnapshotCommands() map[string]apiCmd {
	var confirm string
	confirmFlag := func(fs *flag.FlagSet) {
		fs.StringVar(&confirm, "confirm", "", "the box id to save a box not created here, or the snapshot id to delete it")
	}
	return map[string]apiCmd{
		"save": {label: "sandbox snapshot save", usage: sandboxHubUsage, args: 3, setup: confirmFlag,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				s, err := c.SaveSandboxSnapshot(ctx, pos[0], pos[1], pos[2], confirm)
				return s, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "saved %s (%s)\n", s.ID, s.Status) }, err
			}},
		"list": {label: "sandbox snapshot list", usage: sandboxHubUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.ListSandboxSnapshots(ctx, pos[0])
				return out, func(w io.Writer) {
					tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
					_, _ = fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tFROM BOX\tCREATED")
					for _, s := range out.Snapshots {
						_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.ID, orDash(s.Name), s.Status, orDash(s.SourceBoxID), orDash(s.CreatedAt))
					}
					_ = tw.Flush()
				}, err
			}},
		"delete": {label: "sandbox snapshot delete", usage: sandboxHubUsage, args: 2, setup: confirmFlag,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				err := c.DeleteSandboxSnapshot(ctx, pos[0], pos[1], confirm)
				return map[string]string{"deleted": pos[1]}, func(w io.Writer) { _, _ = fmt.Fprintf(termWriter(w), "deleted %s\n", pos[1]) }, err
			}},
	}
}

func sandboxTemplateCommands() map[string]apiCmd {
	return map[string]apiCmd{
		"list": {label: "sandbox template list", usage: sandboxHubUsage, args: 1,
			run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
				out, err := c.ListSandboxTemplates(ctx, pos[0])
				return out, func(w io.Writer) {
					tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
					_, _ = fmt.Fprintln(tw, "TEMPLATE\tAVAILABLE\tWHY NOT\tDEFAULT")
					for _, t := range out.Templates {
						_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\t%t\n", t.TemplateID, t.Available, orDash(t.Reason), t.Default)
					}
					_ = tw.Flush()
				}, err
			}},
	}
}
