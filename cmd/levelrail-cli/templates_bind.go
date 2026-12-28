package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runTemplatesBind installs a template onto a database that already runs.
func runTemplatesBind(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 02303c87d44d
	var name, db string
	env := stringMapFlag{}
	domains := stringMapFlag{}
	cmd, code, ok := parseComposeCmd(prog, "templates bind", "templates bind <id> --database NAME [--name NAME] [--env KEY=VALUE]... [--domain SERVICE=HOST]...", args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&db, "database", "", "managed database that gets a new login and database for this app")
		fs.StringVar(&name, "name", "", "app name (default: the template id plus a short random suffix)")
		fs.Var(env, "env", "template setting KEY=VALUE (repeatable)")
		fs.Var(domains, "domain", "put a service behind a domain, SERVICE=HOST (repeatable)")
	})
	if !ok {
		return code
	}
	if db == "" {
		_, _ = fmt.Fprintln(stderr, "--database is required")
		return exitUsage
	}
	res, err := cmd.client.InstallTemplate(context.Background(), cmd.args[0], apiclient.TemplateInstallRequest{Name: name, Env: env, Domains: domains, ExistingDatabase: db})
	if err != nil {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("install template %q on %q: %w", cmd.args[0], db, err))
	}
	return renderCompose(stdout, stderr, cmd, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: installed from %s on database server %s\n", res.AppID, cmd.args[0], db)
		for _, n := range res.Notices {
			_, _ = fmt.Fprintf(stdout, "  %s: %s\n", n.Level, n.Message)
		}
	})
}
