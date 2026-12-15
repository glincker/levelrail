package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// agentSafeRoute is one --broker spec: route=https://upstream@SECRET_NAME.
type agentSafeRoute struct {
	Route    string `json:"route"`
	Upstream string `json:"upstream"`
	Secret   string `json:"stored_key"`
}

type agentSafeRouteFlag []agentSafeRoute

func (f *agentSafeRouteFlag) String() string {
	// ref: 825d3b71555a
	if f == nil {
		return ""
	}
	parts := make([]string, len(*f))
	for i, r := range *f {
		parts[i] = r.Route + "=" + r.Upstream + "@" + r.Secret
	}
	return strings.Join(parts, ",")
}

// The secret is split on the last '@' so an upstream path may still hold one.
func (f *agentSafeRouteFlag) Set(s string) error {
	eq := strings.Index(s, "=")
	at := strings.LastIndex(s, "@")
	if eq <= 0 || at <= eq+1 || at == len(s)-1 {
		return fmt.Errorf("invalid broker %q, want route=https://host/path@SECRET_NAME", s)
	}
	*f = append(*f, agentSafeRoute{Route: s[:eq], Upstream: s[eq+1 : at], Secret: s[at+1:]})
	return nil
}

// agentSafePlan is what the command prints in both modes; it names secrets, never values.
type agentSafePlan struct {
	App        string           `json:"app"`
	Applied    bool             `json:"applied"`
	Allow      []appEgressAllow `json:"allow"`
	Routes     []agentSafeRoute `json:"routes"`
	NeverHolds []string         `json:"never_holds"`
	AuditTrail []string         `json:"audit_trail"`
}

func agentSafeUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps agent-safe <name> --allow host:port [--allow ...] [--broker route=https://host/path@SECRET ...] [--apply]

Locks an AI agent app down in one step: outbound traffic is limited to the
--allow hosts plus each broker upstream on its port, and each brokered key
stays in a stored secret that only the proxy next to the app reads.
Without --apply it prints the plan and changes nothing.
`, prog)
}

func runAppsAgentSafe(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps agent-safe", "print the plan as JSON to stdout and nothing else", stderr)
	var allow egressAllowFlag
	var routes agentSafeRouteFlag
	fs.Var(&allow, "allow", "a \"host:port\" the app may reach, repeatable")
	fs.Var(&routes, "broker", "route=https://host/path@SECRET: the proxy adds the stored key, the app never holds it (repeatable)")
	header := fs.String("header", "Authorization", "header every broker route sets")
	prefix := fs.String("prefix", "", "text put before the key in that header, such as \"Bearer \"")
	apply := fs.Bool("apply", false, "make the changes; without it the plan is only printed")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, agentSafeUsage(prog)+"\nFlags:\n")
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps agent-safe", "app name")
	if !ok {
		return exitUsage
	}
	plan, err := buildAgentSafePlan(prog, name, allow, routes)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: apps agent-safe: %v\n", prog, err)
		return exitUsage
	}
	if *apply {
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		if err := applyAgentSafePlan(context.Background(), client, plan, *header, *prefix); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		plan.Applied = true
	}
	return writeScheduledTaskResult(stdout, stderr, of, plan, func() { printAgentSafePlan(stdout, plan) })
}

// buildAgentSafePlan adds every broker upstream to the allowlist, since the proxy shares the app's network.
func buildAgentSafePlan(prog, app string, allow []appEgressAllow, routes []agentSafeRoute) (agentSafePlan, error) {
	if len(allow) == 0 && len(routes) == 0 {
		return agentSafePlan{}, fmt.Errorf("needs at least one --allow or --broker")
	}
	plan := agentSafePlan{App: app, Allow: append([]appEgressAllow(nil), allow...), Routes: routes}
	seen := map[string]bool{}
	for _, a := range allow {
		seen[a.Host+":"+egressPortSpec(a)] = true
	}
	for _, r := range routes {
		u, err := url.Parse(r.Upstream)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return agentSafePlan{}, fmt.Errorf("broker %q: upstream must be an https URL without credentials", r.Route)
		}
		port := 443
		if p := u.Port(); p != "" {
			if port, err = strconv.Atoi(p); err != nil {
				return agentSafePlan{}, fmt.Errorf("broker %q: invalid port", r.Route)
			}
		}
		entry := appEgressAllow{Host: u.Hostname(), Port: port}
		if key := entry.Host + ":" + egressPortSpec(entry); !seen[key] {
			seen[key] = true
			plan.Allow = append(plan.Allow, entry)
		}
		plan.NeverHolds = append(plan.NeverHolds, r.Secret)
	}
	plan.AuditTrail = []string{
		prog + " audit-log --actions credential_broker.,egress_policy.",
		prog + " apps egress log " + app,
	}
	return plan, nil
}

// Allowlist first, so a failed route call leaves the app restricted rather than open.
func applyAgentSafePlan(ctx context.Context, client *apiclient.Client, plan agentSafePlan, header, prefix string) error {
	if _, err := client.SetAppEgressPolicy(ctx, plan.App, setAppEgressPolicyRequest{Mode: "allowlist", Allow: plan.Allow}); err != nil {
		return fmt.Errorf("set egress allowlist for app %q: %w", plan.App, err)
	}
	for _, r := range plan.Routes {
		req := apiclient.AppBrokerRoute{Name: r.Route, Upstream: r.Upstream, Header: header, ValuePrefix: prefix, SecretName: r.Secret}
		if _, err := client.SetAppBroker(ctx, plan.App, req); err != nil {
			return fmt.Errorf("egress allowlist saved, but broker route %q for app %q failed: %w", r.Route, plan.App, err)
		}
	}
	return nil
}

func printAgentSafePlan(out io.Writer, p agentSafePlan) {
	if p.Applied {
		_, _ = fmt.Fprintf(out, "app %s is now agent safe\n", p.App)
	} else {
		_, _ = fmt.Fprintf(out, "plan for app %s (dry run, nothing changed; add --apply)\n", p.App)
	}
	_, _ = fmt.Fprintln(out, "can reach only:")
	for _, a := range p.Allow {
		_, _ = fmt.Fprintf(out, "  - %s:%s\n", a.Host, egressPortSpec(a))
	}
	if len(p.Routes) > 0 {
		_, _ = fmt.Fprintln(out, "never holds these keys (the broker proxy adds them):")
		for _, r := range p.Routes {
			_, _ = fmt.Fprintf(out, "  - %s via route %s to %s\n", r.Secret, r.Route, r.Upstream)
		}
	}
	_, _ = fmt.Fprintln(out, "audit trail:")
	for _, a := range p.AuditTrail {
		_, _ = fmt.Fprintf(out, "  %s\n", a)
	}
}
