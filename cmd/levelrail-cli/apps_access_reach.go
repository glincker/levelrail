package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/edgefw"
)

// accessPresetWords maps the word typed after the app to a preset; "who" only reads.
var accessPresetWords = map[string]string{"who": "", "public": "public", "local": "local", "only": "addresses", "login": "login"}

func isAccessReachCall(args []string) bool {
	if len(args) < 2 || strings.HasPrefix(args[0], "-") {
		return false
	}
	_, ok := accessPresetWords[args[1]]
	return ok
}

const accessReachUsage = `Usage:
  %[1]s apps access <app> who                               who can reach the app, per domain and published port
  %[1]s apps access <app> local   [flags]                   only visitors from private network addresses
  %[1]s apps access <app> only --address CIDR [flags]       only these addresses
  %[1]s apps access <app> login   [flags]                   everyone must sign in first
  %[1]s apps access <app> public  [flags]                   remove the restriction and the sign-in

A preset creates ordinary firewall rules for each domain of the app, or turns on
its sign-in. It shows what changes and asks first, and prints how to undo it.
Your own address keeps access. Certificates keep renewing. Published ports skip
the firewall and the sign-in, so they are listed separately.

Flags:
  --address string     address or CIDR range to let in, repeatable
  --open-path string   path that stays open for everyone, such as /webhooks/*, repeatable
  --no-caller          refuse, instead of adding your address, when you would lose access
  --sign-in string     on or off: also set the sign-in
  --preview            show the changes and stop
  --yes                skip the confirmation prompt
%[2]s`

type accessReachOpts struct {
	addresses, openPaths repeatedFlag
	noCaller, preview    bool
	yes                  bool
	signIn               string
}

func runAppsAccessReach(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o accessReachOpts
	word := args[1]
	c, code, ok := parseCLICall(prog, "apps access", fmt.Sprintf(accessReachUsage, prog, commonFlagsHelp), append([]string{args[0]}, args[2:]...), stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.Var(&o.addresses, "address", "address or CIDR range to let in (repeatable)")
		fs.Var(&o.openPaths, "open-path", "path that stays open for everyone (repeatable)")
		fs.BoolVar(&o.noCaller, "no-caller", false, "refuse when you would lose access")
		fs.StringVar(&o.signIn, "sign-in", "", "on or off")
		fs.BoolVar(&o.preview, "preview", false, "show the changes and stop")
		fs.BoolVar(&o.yes, "yes", false, "skip the confirmation prompt")
	})
	if !ok {
		return code
	}
	app, ok := requireOneArg(c.fs, stderr, prog, "apps access", "app name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	if word == "who" {
		res, err := c.client.GetAppReach(ctx, app)
		if err != nil {
			return c.fail(fmt.Errorf("read who can reach %q: %w", app, err))
		}
		return c.render(res, func() { printAppReach(stdout, res) })
	}
	req := apiclient.AppReachRequest{Preset: accessPresetWords[word], Addresses: o.addresses, OpenPaths: o.openPaths}
	if o.noCaller {
		no := false
		req.AllowCaller = &no
	}
	switch o.signIn {
	case "":
	case "on", "off":
		on := o.signIn == "on"
		req.SignIn = &on
	default:
		return c.invalid("--sign-in must be on or off")
	}
	return applyAccessPreset(ctx, c, prog, app, req, o)
}

func applyAccessPreset(ctx context.Context, c cliCall, prog, app string, req apiclient.AppReachRequest, o accessReachOpts) int {
	plan, err := c.client.PlanAppReach(ctx, app, req)
	if err != nil {
		return c.fail(fmt.Errorf("plan access for %q: %w", app, err))
	}
	if o.preview {
		return c.render(plan, func() { printReachPlan(c.stdout, plan) })
	}
	if plan.Blocked != "" {
		return c.fail(newValidationError("%s", reachBlockedText(plan.Blocked)))
	}
	if !plan.Unchanged {
		if !c.jsonOut {
			printReachPlan(c.stderr, plan)
		}
		if err := confirmAction(stdinSource, c.stderr, "Apply this to "+app, o.yes, "--yes"); err != nil {
			return c.fail(err)
		}
		if err := applyReachSteps(ctx, c.client, app, plan.Steps); err != nil {
			return c.fail(err)
		}
	}
	return c.render(plan, func() {
		if plan.Unchanged {
			_, _ = fmt.Fprintln(c.stdout, "nothing to change")
			return
		}
		_, _ = fmt.Fprintf(c.stdout, "applied %s to %s\nundo: %s\n", plan.Preset, app, undoCommand(prog, app, plan.Undo))
	})
}

type reachStepClient interface {
	CreateFirewallEdgeRule(ctx context.Context, r edgefw.Rule, force bool) (apiclient.FirewallEdgeRule, error)
	DeleteFirewallEdgeRule(ctx context.Context, id string) error
	SetAppLoginGate(ctx context.Context, name string, req apiclient.SetAppLoginGateRequest) (apiclient.AppLoginGateResource, error)
}

// applyReachSteps makes the calls in order. New rules are taken back when one of them cannot be created,
// so a refused step never leaves half a restriction behind.
func applyReachSteps(ctx context.Context, cl reachStepClient, app string, steps []apiclient.AppReachStep) error {
	var created []string
	for i, s := range steps {
		var err error
		switch {
		case s.Kind == "create_rule" && s.Rule != nil:
			var r apiclient.FirewallEdgeRule
			if r, err = cl.CreateFirewallEdgeRule(ctx, *s.Rule, false); err == nil {
				created = append(created, r.ID)
				continue
			}
			for _, id := range slices.Backward(created) {
				err = errors.Join(err, cl.DeleteFirewallEdgeRule(ctx, id))
			}
			return fmt.Errorf("create firewall rule: %w", err)
		case s.Kind == "delete_rule":
			err = cl.DeleteFirewallEdgeRule(ctx, s.RuleID)
		case s.Kind == "sign_in" && s.SignIn != nil:
			_, err = cl.SetAppLoginGate(ctx, app, *s.SignIn)
		default:
			return fmt.Errorf("the server sent a step this version does not know (%s), update the CLI", s.Kind)
		}
		if err != nil {
			return fmt.Errorf("step %d of %d failed, run the same command again to finish: %w", i+1, len(steps), err)
		}
	}
	return nil
}

func undoCommand(prog, app string, u apiclient.AppReachRequest) string {
	word := "public"
	for w, p := range accessPresetWords {
		if p == u.Preset && p != "" {
			word = w
		}
	}
	out := []string{prog, "apps", "access", app, word}
	for _, a := range u.Addresses {
		out = append(out, "--address", a)
	}
	for _, p := range u.OpenPaths {
		out = append(out, "--open-path", "'"+strings.ReplaceAll(p, "'", `'\''`)+"'")
	}
	if u.SignIn != nil {
		state := "off"
		if *u.SignIn {
			state = "on"
		}
		out = append(out, "--sign-in", state)
	}
	return safeTerminalText(strings.Join(out, " "))
}

func reachText(reach string, allowed []string, other int) string {
	switch reach {
	case "machine":
		return "this machine only"
	case "local":
		return "local network"
	case "addresses":
		if other > 0 {
			allowed = append(slices.Clone(allowed), fmt.Sprintf("%d from rules for every domain", other))
		}
		return "only " + strings.Join(allowed, ", ")
	case "internet":
		return "internet"
	case "nobody":
		return "nobody"
	}
	return "unknown"
}

func printReachDomains(out io.Writer, list []apiclient.AppReachDomain) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "DOMAIN\tWHO CAN REACH IT\tSIGN-IN\tOPEN PATHS")
	for _, d := range list {
		signIn := "no"
		if d.SignIn {
			signIn = "yes"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", safeTerminalText(d.Domain), safeTerminalText(reachText(d.Reach, d.Allowed, d.OtherAllowed)), signIn, safeTerminalText(strings.Join(d.OpenPaths, " ")))
	}
	_ = tw.Flush()
}

func printReachPorts(out io.Writer, ports []apiclient.AppReachPort) {
	for _, p := range ports {
		_, _ = fmt.Fprintf(out, "port %d/%s: %s", p.Port, p.Protocol, safeTerminalText(reachText(p.Reach, p.Allowed, 0)))
		if p.SkipsFirewall {
			_, _ = fmt.Fprint(out, "  (skips the web firewall and the sign-in)")
		}
		_, _ = fmt.Fprintln(out)
	}
}

func printAppReach(out io.Writer, r apiclient.AppReach) {
	if len(r.Domains) > 0 {
		printReachDomains(out, r.Domains)
	} else {
		_, _ = fmt.Fprintln(out, "no domain")
	}
	printReachPorts(out, r.Ports)
	switch {
	case r.LocalInstance:
		_, _ = fmt.Fprintln(out, "note: this is a local instance, its domains answer on this machine only")
	case r.BehindNAT:
		_, _ = fmt.Fprintln(out, "note: this server has no public address of its own, so the internet only gets in where a router, cloud or tunnel forwards it")
	}
}

func printReachPlan(out io.Writer, p apiclient.AppReachPlan) {
	if p.Blocked != "" {
		_, _ = fmt.Fprintln(out, "cannot apply:", reachBlockedText(p.Blocked))
		return
	}
	printReachDomains(out, p.After)
	printReachPorts(out, p.Ports)
	if p.CallerAdded {
		_, _ = fmt.Fprintf(out, "your address %s is added so you keep access\n", p.Caller)
	}
	for _, w := range p.Warnings {
		_, _ = fmt.Fprintln(out, "warning:", reachWarningText(w))
	}
	creates, deletes := 0, 0
	for _, s := range p.Steps {
		switch s.Kind {
		case "create_rule":
			creates++
		case "delete_rule":
			deletes++
		case "sign_in":
			_, _ = fmt.Fprintf(out, "sign-in: turned %s\n", map[bool]string{true: "on", false: "off"}[s.SignIn != nil && s.SignIn.Enabled])
		}
	}
	_, _ = fmt.Fprintf(out, "firewall rules: %d added, %d removed\n", creates, deletes)
}

func reachBlockedText(code string) string {
	if s, ok := map[string]string{
		"no_domain":              "this app has no domain, and presets protect domains",
		"local_instance":         "this is a local instance, only this machine reaches its domains already",
		"proxy_hides_addresses":  "a proxy in front hides visitor addresses; list it as a trusted proxy first (APP_INGRESS_TRUSTED_PROXIES)",
		"docker_hides_addresses": "the control plane runs in a container on a VM based Docker engine, so every visitor looks local",
		"visitors_look_local":    "you or recent visitors arrive from this server itself or a container on it, as behind a tunnel or proxy, so addresses do not tell visitors apart; list the proxy as trusted, or run this from another machine",
		"dashboard_domain":       "one of these domains also serves the dashboard",
		"wildcard_only":          "rules name one host, so a wildcard domain cannot be restricted",
		"no_addresses":           "give at least one --address",
		"self_lockout":           "your own address is not included and you would lose access",
		"rule_limit":             "the firewall rule limit would be exceeded",
		"sign_in_unavailable":    "set the platform primary domain first, the sign-in page is served from it",
		"sign_in_inherited":      "the sign-in comes from the parent app, change it there",
	}[code]; ok {
		return s
	}
	return code
}

func reachWarningText(code string) string {
	if s, ok := map[string]string{
		"ports_skip_firewall":     "the published ports above stay reachable, close them with apps exposure --mode proxied",
		"wildcard_not_covered":    "wildcard domains are not covered",
		"earlier_rule_allows":     "a firewall rule placed earlier still lets other visitors in",
		"earlier_rule_blocks":     "a firewall rule placed earlier blocks everyone",
		"webhooks_blocked":        "webhooks from outside services to this app stop, use --open-path to keep them",
		"sign_in_blocks_webhooks": "webhooks and API clients cannot sign in, so their calls to this app stop",
		"caller_unknown":          "your visitor address is not known here, check that you are on the list",
		"check_proxy_addresses":   "if a router or another proxy rewrites addresses, outside visitors can look local",
		"ipv6_looks_public":       "devices at home that connect over IPv6 use a public address and are blocked",
		"deploy_urls_not_covered": "separate URLs of kept deploys are not covered",
	}[code]; ok {
		return s
	}
	return code
}
