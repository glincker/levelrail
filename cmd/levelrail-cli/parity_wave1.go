package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// pathVerb is one API route exposed as a verb: positional args fill the %s slots of path.
type pathVerb struct {
	method string
	path   string
	args   string
	nArgs  int
	help   string
	// body marks verbs that take their JSON body from repeated --set key=value flags.
	body bool
}

// parseSetValue types a --set value so numbers and booleans reach the API as such.
func parseSetValue(v string) any {
	// ref: ac82d956f5b5
	if b, err := strconv.ParseBool(v); err == nil && (v == "true" || v == "false") {
		return b
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return n
	}
	return v
}

func setBody(pairs []string) ([]byte, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	m := make(map[string]any, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			return nil, newValidationError("--set %q must be key=value", p)
		}
		m[k] = parseSetValue(v)
	}
	return json.Marshal(m)
}

func (pv pathVerb) verb(group, name string) parityVerb { return pv.build(group, name, nil) }

// explain names the missing right for a request only root may send.
func (pv pathVerb) explain(err error) error {
	var apiErr *apiclient.APIError
	if pv.method == mPut && pv.path == certExpiryEmailPath && errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
		return fmt.Errorf("this alert email belongs to the whole server, so changing it needs a token with the root ability: %w", err)
	}
	return err
}

// build is verb with an optional rewrite of the final request target, used to add query parameters.
func (pv pathVerb) build(group, name string, rewrite func(string) string) parityVerb {
	var sets stringList
	v := parityVerb{
		label: group + " " + name, args: pv.args, nArgs: pv.nArgs,
		jsonHelp: "print the API result as JSON to stdout and nothing else",
		call: func(ctx context.Context, c *Client, pos []string) (any, error) {
			target := pv.path
			if pv.nArgs > 0 {
				esc := make([]any, len(pos))
				for i, p := range pos {
					esc[i] = url.PathEscape(p)
				}
				target = fmt.Sprintf(pv.path, esc...)
			}
			if rewrite != nil {
				target = rewrite(target)
			}
			var payload []byte
			if pv.body {
				b, err := setBody(sets)
				if err != nil {
					return nil, err
				}
				payload = b
			}
			raw, err := c.Raw(ctx, pv.method, target, payload)
			if err != nil {
				return nil, pv.explain(err)
			}
			if len(strings.TrimSpace(string(raw))) == 0 {
				return map[string]any{"ok": true}, nil
			}
			var out any
			if err := json.Unmarshal(raw, &out); err != nil {
				return string(raw), nil //nolint:nilerr // a non-JSON body is printed as text
			}
			return out, nil
		},
		human: func(out io.Writer, res any, _ []string) { printJSONHuman(out, res) },
	}
	if pv.body {
		v.flags = func(fs *flag.FlagSet) {
			fs.Var(&sets, "set", "request field as key=value, repeatable")
		}
	}
	return v
}

// pathGroup is a named set of pathVerbs under one top-level command.
type pathGroup struct {
	name  string
	intro string
	verbs map[string]pathVerb
}

func (g pathGroup) usage(prog string) string {
	names := make([]string, 0, len(g.verbs))
	for n := range g.verbs {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	fmt.Fprintf(&b, "Usage:\n  %s %s <subcommand> [flags]\n\n%s\n\nSubcommands:\n", prog, g.name, g.intro)
	for _, n := range names {
		v := g.verbs[n]
		fmt.Fprintf(&b, "  %s %s %s\n      %s\n", g.name, n, v.args, v.help)
	}
	b.WriteString("\nEvery subcommand accepts --json, --output and --query.\n")
	return b.String()
}

func (g pathGroup) run(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, g.usage(prog))
		return exitUsage
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, g.usage(prog))
		return exitOK
	}
	pv, ok := g.verbs[args[0]]
	if !ok {
		_, _ = fmt.Fprintf(stderr, "%s: unknown %s subcommand %q\n\n%s", prog, g.name, args[0], g.usage(prog))
		return exitUsage
	}
	return runParityVerb(prog, pv.verb(g.name, args[0]), args[1:], stdout, stderr, lookupEnv)
}

const (
	mGet    = "GET"
	mPost   = "POST"
	mPut    = "PUT"
	mDelete = "DELETE"
)

func parityWave1Groups() map[string]pathGroup {
	return map[string]pathGroup{
		"summary":      summaryGroup(),
		"catalog":      catalogGroup(),
		"limits":       limitsGroup(),
		"policy-tools": policyGroup(),
		"mailtools":    mailToolsGroup(),
	}
}

func runParityWave1(prog, group string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return parityWave1Groups()[group].run(prog, args, stdout, stderr, lookupEnv)
}

func summaryGroup() pathGroup {
	return pathGroup{name: "summary", intro: "Read-only roll-ups of the whole instance, one per area.", verbs: map[string]pathVerb{
		"backups":               {mGet, "/api/v1/backups/summary", "", 0, "backup health across every resource", false},
		"backups-fleet":         {mGet, "/api/v1/backups/fleet", "", 0, "backup state per resource, fleet wide", false},
		"security":              {mGet, "/api/v1/security/summary", "", 0, "security counts by severity", false},
		"findings":              {mGet, "/api/v1/security/findings", "", 0, "open security findings", false},
		"usage":                 {mGet, "/api/v1/usage/summary", "", 0, "resource usage totals", false},
		"slo":                   {mGet, "/api/v1/slo/summary", "", 0, "service level objectives and their budgets", false},
		"pipelines":             {mGet, "/api/v1/pipelines/summary", "", 0, "pipeline run counts and recent failures", false},
		"cloud":                 {mGet, "/api/v1/cloud/summary", "", 0, "connected cloud accounts and spend", false},
		"cloud-access":          {mGet, "/api/v1/me/cloud-access", "", 0, "the cloud actions you hold on each account", false},
		"cloud-resources":       {mGet, "/api/v1/cloud/resources", "", 0, "resources found in connected clouds", false},
		"overview":              {mGet, "/api/v1/overview", "", 0, "the client home: apps, alerts and attention in one call", false},
		"client-capabilities":   {mGet, "/api/v1/client-capabilities", "", 0, "what this server offers a native client", false},
		"connect-info":          {mGet, "/api/v1/client/connect-info", "", 0, "what a person needs to connect another computer", false},
		"csp-reports":           {mGet, "/api/v1/system/csp-reports", "", 0, "recent content security policy violations", false},
		"node-inventory":        {mGet, "/api/v1/nodes/inventory", "", 0, "hardware and software of every node", false},
		"node-profile":          {mGet, "/api/v1/nodes/%s/profile", "<id>", 1, "what one node is set up for", false},
		"snmp-history":          {mGet, "/api/v1/network-devices/%s/snmp/history", "<id>", 1, "recent SNMP readings of a network device", false},
		"session-policy-impact": {mGet, "/api/v1/security/session-policies/%s/impact", "<team-id>", 1, "who a session policy would sign out", false},
		"digitalocean-oauth":    {mGet, "/api/v1/cloud-accounts/oauth/digitalocean/status", "", 0, "whether DigitalOcean sign-in is set up", false},
		"existing-databases":    {mGet, "/api/v1/service-templates/%s/existing-databases", "<template-id>", 1, "databases a template install can reuse", false},
		"app-login-create":      {mPost, "/api/v1/databases/%s/app-logins", "<database>", 1, "create a new database and its owner with --set key=value", true},
		"app-login-delete":      {mDelete, "/api/v1/databases/%s/app-logins/%s", "<database> <login>", 2, "drop an app login and its data", false},
		"sleep":                 {mGet, "/api/v1/sleep/overview", "", 0, "apps that sleep when idle and their state", false},
		"home":                  {mGet, "/api/v1/home/bundle", "", 0, "what the dashboard home shows, in one call", false},
		"build-farm":            {mGet, "/api/v1/builds/farm", "", 0, "build runners and their load", false},
		"go-live":               {mGet, "/api/v1/go-live/status", "", 0, "go-live readiness across apps", false},
		"host-readiness":        {mGet, "/api/v1/doctor/host-readiness", "", 0, "whether this host can run apps", false},
		"observability":         {mGet, "/api/v1/settings/observability", "", 0, "observability settings in effect", false},
		"changes":               {mGet, "/api/v1/events/changes", "", 0, "recent changes across the instance", false},
		"mobile":                {mGet, "/api/v1/mobile/overview", "", 0, "paired mobile devices and their state", false},
		"cloudflare":            {mGet, "/api/v1/cloudflare/inventory/summary", "", 0, "Cloudflare zones, tunnels and records in counts", false},
		"expiring-certs":        {mGet, "/api/v1/security/certificates/expiring", "", 0, "certificates close to expiry", false},
		"backup-status":         {mGet, "/api/v1/system/backups/status", "", 0, "control plane backup status", false},
		"storage":               {mGet, "/api/v1/system/storage/inventory", "", 0, "what uses disk on this host", false},
	}}
}

func catalogGroup() pathGroup {
	return pathGroup{name: "catalog", intro: "Lists of built-in choices the dashboard offers: templates, presets, schemas and field descriptors.", verbs: map[string]pathVerb{
		"stack-templates":      {mGet, "/api/v1/stack-templates", "", 0, "stack templates", false},
		"stack-template":       {mGet, "/api/v1/stack-templates/%s", "<id>", 1, "one stack template", false},
		"stack-render":         {mPost, "/api/v1/stack-templates/%s/render", "<id>", 1, "render a stack template, values through --set", true},
		"project-templates":    {mGet, "/api/v1/project-templates", "", 0, "project templates", false},
		"project-render":       {mPost, "/api/v1/project-templates/%s/render", "<id>", 1, "render a project template, values through --set", true},
		"pipeline-templates":   {mGet, "/api/v1/pipelines/templates", "", 0, "pipeline templates", false},
		"pipeline-template":    {mGet, "/api/v1/pipelines/templates/%s", "<id>", 1, "one pipeline template", false},
		"pipeline-schema":      {mGet, "/api/v1/pipelines/schema", "", 0, "JSON schema of a pipeline file", false},
		"apply-schema":         {mGet, "/api/v1/apply/schema", "", 0, "JSON schema of an apply document", false},
		"dns-templates":        {mGet, "/api/v1/dns/templates", "", 0, "DNS record templates", false},
		"function-starters":    {mGet, "/api/v1/functions/starters", "", 0, "function starter templates", false},
		"registry-vendors":     {mGet, "/api/v1/registry-vendors", "", 0, "container registries Levelrail knows", false},
		"health-presets":       {mGet, "/api/v1/health-presets", "", 0, "health check presets", false},
		"webhook-events":       {mGet, "/api/v1/event-webhook-types", "", 0, "event types a webhook can subscribe to", false},
		"storage-env-keys":     {mGet, "/api/v1/storage-env-keys", "", 0, "environment keys storage bindings inject", false},
		"database-providers":   {mGet, "/api/v1/external-databases/providers", "", 0, "external database providers", false},
		"org-presets":          {mGet, "/api/v1/organizations/presets", "", 0, "organization presets", false},
		"iam-catalog":          {mGet, "/api/v1/iam/catalog", "", 0, "actions a policy can allow", false},
		"iam-principals":       {mGet, "/api/v1/iam/principals", "", 0, "principals a policy can attach to", false},
		"iam-resources":        {mGet, "/api/v1/iam/resources", "", 0, "resources a policy can name", false},
		"fields":               {mGet, "/api/v1/field-descriptors/%s", "<resource>", 1, "form field descriptors for a resource kind", false},
		"backup-target-fields": {mGet, "/api/v1/backup-targets/field-descriptors", "", 0, "form fields for backup targets", false},
		"log-drain-fields":     {mGet, "/api/v1/log-drains/field-descriptors", "", 0, "form fields for log drains", false},
		"engine-latest":        {mGet, "/api/v1/database-engines/%s/latest", "<engine>", 1, "latest version of a database engine", false},
		"mail-audiences":       {mGet, "/api/v1/mail/audience-options", "", 0, "audiences a broadcast can target", false},
		"plugin-panels":        {mGet, "/api/v1/plugin-panels", "", 0, "panels plugins add to the dashboard", false},
	}}
}

func limitsGroup() pathGroup {
	// Full path literals so the parity report counts these routes as covered.
	const envQ, projQ, teamQ = "/api/v1/environments/%s/quota", "/api/v1/projects/%s/quota", "/api/v1/teams/%s/quota"
	return pathGroup{name: "limits", intro: "Resource limits per environment, project or team.", verbs: map[string]pathVerb{
		"environment-show":  {mGet, envQ, "<id>", 1, "show the resource limits of an environment", false},
		"environment-set":   {mPut, envQ, "<id>", 1, "set limits on an environment with --set key=value", true},
		"environment-clear": {mDelete, envQ, "<id>", 1, "remove the limits of an environment", false},
		"project-show":      {mGet, projQ, "<id>", 1, "show the resource limits of a project", false},
		"project-set":       {mPut, projQ, "<id>", 1, "set limits on a project with --set key=value", true},
		"project-clear":     {mDelete, projQ, "<id>", 1, "remove the limits of a project", false},
		"team-show":         {mGet, teamQ, "<id>", 1, "show the resource limits of a team", false},
		"team-set":          {mPut, teamQ, "<id>", 1, "set limits on a team with --set key=value", true},
		"team-clear":        {mDelete, teamQ, "<id>", 1, "remove the limits of a team", false},
		"bootstrap-show":    {mGet, "/api/v1/bootstrap-scripts/limits", "", 0, "show the size and count limits of bootstrap scripts", false},
		"bootstrap-set":     {mPut, "/api/v1/bootstrap-scripts/limits", "", 0, "set bootstrap script limits with --set key=value", true},
	}}
}

func policyGroup() pathGroup {
	return pathGroup{name: "policy-tools", intro: "Check access policies before you attach them.", verbs: map[string]pathVerb{
		"validate": {mPost, "/api/v1/iam/policies/validate", "", 0, "check a policy document, fields through --set", true},
		"preview":  {mPost, "/api/v1/iam/preview", "", 0, "preview what a policy change would allow", true},
		"match":    {mPost, "/api/v1/iam/resources/match", "", 0, "list resources a pattern matches", true},
		"versions": {mGet, "/api/v1/iam/policies/%s/versions", "<policy-id>", 1, "version history of a policy", false},
		"render":   {mPost, "/api/v1/iam/policy-templates/%s/render", "<template-id>", 1, "render a policy template, values through --set", true},
	}}
}

const certExpiryEmailPath = "/api/v1/alert-defaults/cert-expiry/email"

func mailToolsGroup() pathGroup {
	return pathGroup{name: "mailtools", intro: "Mail template history, test sends and system email keys.", verbs: map[string]pathVerb{
		"template-versions": {mGet, "/api/v1/mail/templates/%s/versions", "<key>", 1, "version history of a mail template", false},
		"template-restore":  {mPost, "/api/v1/mail/templates/%s/versions/%s/restore", "<key> <version>", 2, "restore an earlier template version", false},
		"template-test":     {mPost, "/api/v1/mail/templates/%s/test", "<key>", 1, "send a test mail, recipient through --set to=<address>", true},
		"broadcast-test":    {mPost, "/api/v1/mail/broadcasts/test", "", 0, "send a broadcast test, fields through --set", true},
		"audience-preview":  {mPost, "/api/v1/mail/audience/preview", "", 0, "count who an audience would reach, fields through --set", true},
		"system-disable":    {mPost, "/api/v1/mail/system-email/disable", "", 0, "turn off built-in system email", false},
		"system-rotate":     {mPost, "/api/v1/mail/system-email/rotate", "", 0, "rotate the system email key", false},
		"alert-email-show":  {mGet, certExpiryEmailPath, "", 0, "show the certificate expiry alert email", false},
		"alert-email-set":   {mPut, certExpiryEmailPath, "", 0, "change the certificate expiry alert email with --set (needs root)", true},
	}}
}
