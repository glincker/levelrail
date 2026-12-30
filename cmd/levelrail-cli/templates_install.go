package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runTemplatesInstall implements "templates install <id>": renders a
// manifest template with --env and --domain values and deploys it as a
// compose stack (POST /api/v1/service-templates/{id}/install).
func runTemplatesInstall(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var name, project, node string
	var allowPlatform, managedDB bool
	var dbName, mailProvider, mailFrom string
	var noHold bool
	env := stringMapFlag{}
	domains := stringMapFlag{}
	var grants stringListFlag
	var protect templateProtectFlags
	var wf *stackWaitFlags
	cmd, code, ok := parseComposeCmd(prog, "templates install", "templates install <id> [--name NAME] [--project ID] [--env KEY=VALUE]... [--domain SERVICE=HOST]... [--grant CLASS]... [--node NAME|KEY=VALUE] [--allow-platform-mismatch] [--managed-database] [--database-name NAME] [--mail-provider ID] [--mail-from ADDRESS] [--no-hold] [--protect] [--backup-target ID] [--dry-run] "+stackWaitUsage, args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		wf = bindStackWaitFlags(fs)
		fs.StringVar(&name, "name", "", "app name (default: the template id plus a short random suffix)")
		fs.StringVar(&project, "project", "", "group the installed services under this project id")
		fs.Var(env, "env", "template setting KEY=VALUE (repeatable; see templates get <id>)")
		fs.Var(domains, "domain", "put a service behind a domain, SERVICE=HOST (repeatable)")
		fs.StringVar(&node, "node", "", "install on this node (name or id), or the least loaded node matching KEY=VALUE labels")
		fs.BoolVar(&allowPlatform, "allow-platform-mismatch", false, "install even when the template has no verified build for this host's architecture")
		fs.Var(&grants, "grant", "acknowledge a capability class the template declares, e.g. docker_api (repeatable)")
		fs.BoolVar(&managedDB, "managed-database", false, "use a managed database instead of the template's bundled one (see templates get <id>)")
		fs.StringVar(&dbName, "database-name", "", "managed database name for --managed-database (default: derived from the app name)")
		fs.StringVar(&mailProvider, "mail-provider", "", "send the app's mail through this connected provider (see settings email providers)")
		fs.StringVar(&mailFrom, "mail-from", "", "sender address for --mail-provider (default: the provider's own)")
		fs.BoolVar(&noHold, "no-hold", false, "open the app to visitors right away, even when its first visitor becomes the administrator or its default login is public")
		protect.register(fs)
	})
	if !ok {
		return code
	}
	if mailFrom != "" && mailProvider == "" {
		_, _ = fmt.Fprintln(stderr, "--mail-from needs --mail-provider")
		return exitUsage
	}
	// One lookup serves the domain hint and the grant check; a failed lookup never blocks an install.
	detail, derr := cmd.client.GetServiceTemplate(context.Background(), cmd.args[0])
	if derr == nil {
		if missing := unacknowledgedGrants(detail, grants); len(missing) > 0 {
			_, _ = fmt.Fprintf(stderr, "template %q declares elevated access (%s); re-run with %s to confirm\n", cmd.args[0], strings.Join(missing, ", "), grantFlags(missing))
			return exitUsage
		}
		warnTemplateNeedsDomain(stderr, prog, cmd.args[0], detail, len(domains) > 0)
		warnTemplateHardware(cmd.client, stderr, cmd.args[0], detail, node)
	}
	words, werr := scheduleFromWords("backup-schedule", &protect.schedule)
	if werr != nil {
		return reportError(stdout, stderr, cmd.json, werr)
	}
	nodeID, nodeSelector := apiclient.NodeRefFields(node)
	req := apiclient.TemplateInstallRequest{Name: name, Env: env, Domains: domains, ProjectID: project, AllowPlatformMismatch: allowPlatform, NodeID: nodeID, NodeSelector: nodeSelector, Protect: protect.request(), ManagedDatabase: managedDB, DatabaseName: dbName}
	if mailProvider != "" {
		req.Mail = &apiclient.TemplateMailRequest{ProviderID: mailProvider, From: mailFrom}
	}
	if noHold {
		hold := false
		req.HoldSetup = &hold
	}
	if protect.dryRun {
		return runTemplatesInstallPlan(cmd, stdout, stderr, cmd.args[0], req)
	}
	if err := wf.snapshot(cmd.client, name); err != nil {
		return reportError(stdout, stderr, cmd.json, err)
	}
	res, err := cmd.client.InstallTemplate(context.Background(), cmd.args[0], req)
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("install template %q: %w", cmd.args[0], err))
	}
	words.print(stderr, "")
	human := func() {
		_, _ = fmt.Fprintf(stdout, "%s: installed from %s, %d service(s)\n", res.AppID, cmd.args[0], len(res.Services))
		for _, s := range res.Services {
			_, _ = fmt.Fprintf(stdout, "  %s\t%s\n", s.Name, s.Image)
		}
		if res.ManagedDatabase != "" {
			_, _ = fmt.Fprintf(stdout, "managed database: %s\n", res.ManagedDatabase)
		}
		switch {
		case res.Protection != nil:
			printTemplateProtection(stdout, *res.Protection)
		case req.Protect != nil:
			_, _ = fmt.Fprintln(stdout, "backups: the server returned no protection report, so assume nothing was scheduled")
		}
		for _, n := range res.Notices {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", n.Level, n.Message)
		}
		printServiceAddresses(stdout, prog, res.Services)
		printTemplateSetup(stdout, prog, res.AppID, res.Setup)
		_, _ = fmt.Fprintf(stdout, "watch it converge: %s compose status %s\n", prog, res.AppID)
		_, _ = fmt.Fprintf(stdout, "address and login: %s templates login %s\n", prog, res.AppID)
	}
	if *wf.on {
		return renderTemplateWait(cmd, prog, wf, res, stdout, stderr, lookupEnv, human)
	}
	return renderCompose(stdout, stderr, cmd, res, human)
}

// unacknowledgedGrants lists declared capability classes the caller did not confirm with --grant.
func unacknowledgedGrants(d apiclient.ServiceTemplateDetail, given []string) []string {
	if d.Manifest == nil {
		return nil
	}
	have := map[string]bool{}
	for _, g := range given {
		have[g] = true
	}
	seen := map[string]bool{}
	var missing []string
	for _, c := range d.Manifest.Capabilities {
		if !have[c.Class] && !seen[c.Class] {
			seen[c.Class] = true
			missing = append(missing, c.Class)
		}
	}
	sort.Strings(missing)
	return missing
}

func grantFlags(classes []string) string {
	parts := make([]string, len(classes))
	for i, c := range classes {
		parts[i] = "--grant " + c
	}
	return strings.Join(parts, " ")
}

// printServiceAddresses lists where each web service answers, or how to give it a domain.
func printServiceAddresses(stdout io.Writer, prog string, services []apiclient.AppResource) {
	for _, s := range services {
		switch {
		case len(s.Domains) > 0:
			for _, d := range s.Domains {
				_, _ = fmt.Fprintf(stdout, "%s: https://%s\n", s.Name, d)
			}
		case s.Port > 0:
			_, _ = fmt.Fprintf(stdout, "%s: no domain attached, add one with: %s domains add %s <domain>\n", s.Name, prog, s.Name)
		}
	}
}

// warnTemplateNeedsDomain warns, never refuses: a bare-IP test install must still go through.
func warnTemplateNeedsDomain(stderr io.Writer, prog, id string, detail apiclient.ServiceTemplateDetail, haveDomain bool) {
	if haveDomain || !detail.NeedsDomain {
		return
	}
	_, _ = fmt.Fprintf(stderr, "warning: template %q needs a domain but none was given; it installs anyway, add one with --domain SERVICE=HOST (see %s templates get %s)\n", id, prog, id)
}
