package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func sessionPolicyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s session-policy list                         show every team's session policy
  %[1]s session-policy set <team-id> [--idle 30m] [--max-age 12h] [--allow CIDR ...] [--require-mfa]
                                                    [--max-sessions N] [--on-limit evict_oldest|reject]
                                                    change a team's policy (omitted values stay, --allow "" clears the IP allowlist)
  %[1]s session-policy clear <team-id>              remove a team's policy
  %[1]s session-policy effective                    show the policy that applies to you and your address
  %[1]s session-policy instance                     show the limits that apply to everyone
  %[1]s session-policy instance-set [--max-age 24h] [--idle 8h|off] [--remember-days N] [--remember-idle 168h|off]
                                                    [--max-sessions N] [--notice 5m] [--yes]
                                                    change them; omitted values stay, team policies can only tighten them
  %[1]s session-policy sign-out-everyone --yes      end every dashboard session (API tokens keep working)

Locked out by an IP allowlist? On the host run: levelrail access-policy-reset --yes
`, prog)
}

// allowListFlag collects --allow values; an empty one adds nothing, so --allow "" sends an empty list.
type allowListFlag []string

func (a *allowListFlag) String() string { return strings.Join(*a, ",") }

func (a *allowListFlag) Set(v string) error {
	if v = strings.TrimSpace(v); v != "" {
		*a = append(*a, v)
	}
	return nil
}

// runSessionPolicy dispatches "session-policy <verb>".
func runSessionPolicy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := cliCtx{prog: prog, stdout: stdout, stderr: stderr, lookupEnv: lookupEnv}
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, sessionPolicyUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, sessionPolicyUsage(prog))
		return exitOK
	case "list":
		return c.runAPI("session-policy list", "session-policy list [flags]", rest, nil,
			func(ctx context.Context, cl *Client, _ *flag.FlagSet) (any, func(), error) {
				ps, err := cl.ListSessionPolicies(ctx)
				return ps, c.printSessionPolicies(ps...), err
			})
	case "set":
		var req apiclient.SessionPolicyRequest
		var allow allowListFlag
		return c.runAPI("session-policy set", "session-policy set <team-id> [policy flags] [flags]", rest,
			func(fs *flag.FlagSet) {
				fs.StringVar(&req.IdleTimeout, "idle", "", "end sessions unused for this long, at least 5m (empty: off)")
				fs.StringVar(&req.MaxLifetime, "max-age", "", "end sessions older than this, at least 15m (empty: off)")
				fs.Var(&allow, "allow", "IP or CIDR allowed to use sessions and tokens, repeatable; omitted keeps the stored list, --allow \"\" clears it")
				fs.BoolVar(&req.RequireMFA, "require-mfa", false, "require a second factor for password sign-ins")
				fs.IntVar(&req.MaxSessions, "max-sessions", 0, "cap concurrent sessions per user, 0 for no cap")
				fs.StringVar(&req.OnLimit, "on-limit", "", "over the cap: evict_oldest (default) or reject the new sign-in")
			},
			func(ctx context.Context, cl *Client, fs *flag.FlagSet) (any, func(), error) {
				team, err := oneArg(fs, "team id")
				if err != nil {
					return nil, nil, err
				}
				req.IPAllowlist = append([]string{}, allow...)
				// The PUT replaces the policy, so keep the rules not passed.
				if anyUnset(fs, "idle", "max-age", "allow", "require-mfa", "max-sessions", "on-limit") {
					stored, err := cl.ListSessionPolicies(ctx)
					if err != nil {
						return nil, nil, fmt.Errorf("read session policy: %w", err)
					}
					for _, cur := range stored {
						if cur.TeamID != team {
							continue
						}
						if req, err = overlaySupplied(fs, cur, req, map[string]string{"idle": "idle_timeout",
							"max-age": "max_lifetime", "allow": "ip_allowlist", "max-sessions": "max_concurrent_sessions"}); err != nil {
							return nil, nil, err
						}
					}
				}
				p, err := cl.SetSessionPolicy(ctx, team, req)
				return p, c.printSessionPolicies(p), err
			})
	case "clear":
		return c.runAPI("session-policy clear", "session-policy clear <team-id> [flags]", rest, nil,
			func(ctx context.Context, cl *Client, fs *flag.FlagSet) (any, func(), error) {
				team, err := oneArg(fs, "team id")
				if err != nil {
					return nil, nil, err
				}
				if err := cl.ClearSessionPolicy(ctx, team); err != nil {
					return nil, nil, err
				}
				_, _ = fmt.Fprintf(c.stdout, "session policy for %s removed\n", team)
				return nil, nil, nil
			})
	case "instance":
		return c.runAPI("session-policy instance", "session-policy instance [flags]", rest, nil,
			func(ctx context.Context, cl *Client, _ *flag.FlagSet) (any, func(), error) {
				p, err := cl.InstanceSessionPolicy(ctx)
				return p, c.printInstanceSessionPolicy(p), err
			})
	case "instance-set":
		return c.runInstanceSessionPolicySet(rest)
	case "sign-out-everyone":
		return c.runSignOutEveryone(rest)
	case "effective":
		return c.runAPI("session-policy effective", "session-policy effective [flags]", rest, nil,
			func(ctx context.Context, cl *Client, _ *flag.FlagSet) (any, func(), error) {
				e, err := cl.EffectiveSessionPolicy(ctx)
				return e, func() {
					_, _ = fmt.Fprintf(c.stdout, "idle timeout:  %s\nmax lifetime:  %s\nrequire mfa:   %t\nmax sessions:  %s\nallowlists:    %d\nyour address:  %s (allowed: %t)\n",
						orOff(e.IdleTimeout), orOff(e.MaxLifetime), e.RequireMFA, sessionCapLabel(e.MaxSessions, e.OnLimit), e.AllowLists, e.YourAddress, e.Allowed)
				}, err
			})
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown session-policy subcommand %q\n\n%s", prog, args[0], sessionPolicyUsage(prog))
	return exitUsage
}

func orOff(s string) string {
	if s == "" {
		return "off"
	}
	return s
}

func (c cliCtx) printSessionPolicies(ps ...apiclient.SessionPolicy) func() {
	return func() {
		tw := tabwriter.NewWriter(termWriter(c.stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "TEAM\tIDLE\tMAX AGE\tMFA\tSESSIONS\tALLOWLIST")
		for _, p := range ps {
			list := strings.Join(p.IPAllowlist, ",")
			if list == "" {
				list = "any"
			}
			_, _ = fmt.Fprintf(tw, "%s (%s)\t%s\t%s\t%t\t%s\t%s\n", p.TeamName, p.TeamID, orOff(p.IdleTimeout), orOff(p.MaxLifetime), p.RequireMFA, sessionCapLabel(p.MaxSessions, p.OnLimit), list)
		}
		_ = tw.Flush()
	}
}

func sessionCapLabel(n int, onLimit string) string {
	if n <= 0 {
		return "off"
	}
	return fmt.Sprintf("%d (%s)", n, onLimit)
}

func (c cliCtx) runInstanceSessionPolicySet(args []string) int {
	var maxAge, idle, rememberIdle, notice string
	var remember, maxSessions int
	var yes bool
	return c.runAPI("session-policy instance-set", "session-policy instance-set [limit flags] [flags]", args,
		func(fs *flag.FlagSet) {
			fs.StringVar(&maxAge, "max-age", "", "longest a session lasts after sign-in, 15m to 2160h")
			fs.StringVar(&idle, "idle", "", "sign out after this long unused, 5m to 2160h, or off")
			fs.IntVar(&remember, "remember-days", 0, "days a session lasts with Keep me signed in, 0 to 90, 0 hides the choice")
			fs.StringVar(&rememberIdle, "remember-idle", "", "sign a kept session out after this long unused, 5m to 2160h, or off")
			fs.IntVar(&maxSessions, "max-sessions", 0, "sessions one person can hold, the oldest is signed out over it, 0 for no limit")
			fs.StringVar(&notice, "notice", "", "warn this long before a session ends, 1m to 1h")
			fs.BoolVar(&yes, "yes", false, "accept longer sessions, or ending sessions that are live now")
		},
		func(ctx context.Context, cl *Client, fs *flag.FlagSet) (any, func(), error) {
			req := apiclient.InstanceSessionPolicyRequest{Confirm: yes}
			changed := false
			fs.Visit(func(f *flag.Flag) {
				switch f.Name {
				case "max-age":
					req.MaxLifetime = &maxAge
				case "idle":
					if idle == "off" {
						idle = ""
					}
					req.IdleTimeout = &idle
				case "remember-days":
					req.RememberDays = &remember
				case "remember-idle":
					if rememberIdle == "off" {
						rememberIdle = ""
					}
					req.RememberIdle = &rememberIdle
				case "max-sessions":
					req.MaxSessions = &maxSessions
				case "notice":
					req.ExpiryNotice = &notice
				default:
					return
				}
				changed = true
			})
			if !changed {
				return nil, nil, errors.New("nothing to change: pass at least one of --max-age, --idle, --remember-days, --remember-idle, --max-sessions, --notice")
			}
			p, err := cl.SetInstanceSessionPolicy(ctx, req)
			var apiErr *apiclient.APIError
			if !yes && errors.As(err, &apiErr) && apiErr.Code == "confirmation_required" {
				err = fmt.Errorf("%w (rerun with --yes)", err)
			}
			return p, c.printInstanceSessionPolicy(p), err
		})
}

func (c cliCtx) runSignOutEveryone(args []string) int {
	var yes bool
	return c.runAPI("session-policy sign-out-everyone", "session-policy sign-out-everyone --yes [flags]", args,
		func(fs *flag.FlagSet) {
			fs.BoolVar(&yes, "yes", false, "confirm ending every dashboard session")
		},
		func(ctx context.Context, cl *Client, _ *flag.FlagSet) (any, func(), error) {
			if !yes {
				return nil, nil, errors.New("this signs everyone out of the dashboard: rerun with --yes")
			}
			res, err := cl.RevokeAllSessions(ctx, true)
			if err == nil && res.Failed > 0 {
				err = fmt.Errorf("%d sessions ended, but %d accounts failed: run it again", res.Revoked, res.Failed)
			}
			return res, func() { _, _ = fmt.Fprintf(c.stdout, "signed out %d sessions; API tokens keep working\n", res.Revoked) }, err
		})
}

func (c cliCtx) printInstanceSessionPolicy(p apiclient.InstanceSessionPolicy) func() {
	return func() {
		remember, perPerson := "off", "no limit"
		if p.RememberDays > 0 {
			remember = fmt.Sprintf("%d days, idle timeout %s", p.RememberDays, orOff(p.RememberIdle))
		}
		if p.MaxSessions > 0 {
			perPerson = fmt.Sprintf("%d (evict_oldest)", p.MaxSessions)
		}
		_, _ = fmt.Fprintf(c.stdout, "max lifetime:   %s\nidle timeout:   %s\nkeep signed in: %s\nmax sessions:   %s\nwarn before:    %s\nlive now:       %d sessions, %d people\n",
			p.MaxLifetime, orOff(p.IdleTimeout), remember, perPerson, p.ExpiryNotice, p.LiveSessions, p.LivePeople)
	}
}
