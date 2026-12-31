package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/clistyle"
)

// helpTopic groups verbs for "help <topic>". A name must never be a command, or it would hide that command's help.
type helpTopic struct {
	name, title string
	verbs       []string
}

var helpTopics = []helpTopic{
	{"shipping", "Ship and run apps", []string{"up", "deploy", "rollback", "restart", "apps", "import", "git", "preview", "previews", "release-groups", "deployments", "builds", "images"}},
	{"data", "Databases, backups and storage", []string{"databases", "backup", "restore", "backups", "pitr", "app-volume-backups", "backup-targets", "storage"}},
	{"networking", "Domains, certificates and traffic", []string{"domains", "dns", "certs", "lb", "cdn", "cache", "cloudflare", "cloudflare-tunnel", "tailscale", "network", "private-networks", "firewall"}},
	{"servers", "Nodes, builders and the control plane", []string{"nodes", "builders", "builder", "vm", "dev", "status", "upgrade", "updates", "update", "clusters"}},
	{"observe", "Logs, metrics and alerts", []string{"logs", "metrics", "errors", "diagnose", "attention", "monitors", "alerts", "channels", "traffic", "dashboards", "status-page", "events"}},
	{"access", "Sign in, secrets and security", []string{"login", "env", "shared-env", "vault", "security", "policy", "signers", "audit-log", "audit-verify", "time-machine", "registry-credentials"}},
	{"automation", "CI, files as code and agents", []string{"pipelines", "apply", "diff", "export", "stack", "hook", "event-webhooks", "webhooks", "ai-control", "mcp-clients", "tui"}},
}

// helpTopicList is the output of "help topics".
func helpTopicList(prog string) string {
	// ref: 0c82d0dd2f9d
	var b strings.Builder
	b.WriteString("Topics:\n")
	for _, t := range helpTopics {
		fmt.Fprintf(&b, "  %s help %-12s %s\n", prog, t.name, t.title)
	}
	b.WriteString("\nScripting:\n")
	for _, g := range helpGuides {
		fmt.Fprintf(&b, "  %s help %-12s %s\n", prog, g.name, g.title)
	}
	return b.String()
}

// printHelpTopic writes one group and reports false when name is not a topic.
func printHelpTopic(prog, name string, w io.Writer, lookupEnv func(string) (string, bool)) bool {
	for _, g := range helpGuides {
		if g.name == name {
			_, _ = fmt.Fprintf(w, "%s\n%s", helpStyler(w, lookupEnv).Accent(g.title+":"), g.body(prog))
			return true
		}
	}
	for _, t := range helpTopics {
		if t.name != name {
			continue
		}
		st := helpStyler(w, lookupEnv)
		_, _ = fmt.Fprintf(w, "%s\n", st.Accent(t.title+":"))
		// Lines come from the full usage list, so experimental gating applies here too.
		for _, verb := range t.verbs {
			for _, line := range usageLinesFor(prog, []string{verb}) {
				_, _ = fmt.Fprintln(w, line)
			}
		}
		_, _ = fmt.Fprintf(w, "\nRun \"%s <command> -h\" for its flags, \"%s help topics\" for other groups.\n", prog, prog)
		return true
	}
	return false
}

func helpStyler(w io.Writer, lookupEnv func(string) (string, bool)) clistyle.Styler {
	mode := clistyle.DetectMode(clistyle.Lookup(lookupEnv), w, clistyle.Options{NoColor: noColorFlag, CI: ciMode})
	st := clistyle.New(mode, false)
	if activeTheme.Name != "" {
		st = st.WithTheme(activeTheme)
	}
	return st
}

// writeSimpleHelp prints the short help with its headings painted; without color it equals simpleUsage.
func writeSimpleHelp(prog string, w io.Writer, lookupEnv func(string) (string, bool)) {
	st := helpStyler(w, lookupEnv)
	lines := strings.Split(simpleUsage(prog), "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, " ") && strings.HasSuffix(line, ":") {
			lines[i] = st.Accent(line)
		}
	}
	_, _ = io.WriteString(w, strings.Join(lines, "\n"))
}
