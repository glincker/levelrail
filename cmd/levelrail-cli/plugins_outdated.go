package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// outdatedPlugin is one installed plugin with a newer signed listing and what it would change.
type outdatedPlugin struct {
	Name             string   `json:"name"`
	Source           string   `json:"source"`
	Installed        string   `json:"installed_version"`
	Latest           string   `json:"latest_version"`
	Changelog        string   `json:"changelog"`
	AddedAbilities   []string `json:"added_abilities"`
	RemovedAbilities []string `json:"removed_abilities"`
	AddedHosts       []string `json:"added_hosts"`
	RemovedHosts     []string `json:"removed_hosts"`
	Error            string   `json:"error,omitempty"`
}

func outdatedPlugins(ctx context.Context, c *apiclient.Client, entries []apiclient.MarketplaceEntry) []outdatedPlugin {
	// ref: 627bd7730be5
	out := []outdatedPlugin{}
	for _, e := range entries {
		if !e.UpdateAvailable {
			continue
		}
		o := outdatedPlugin{Name: e.ID, Source: e.SourceID, Installed: e.InstalledVersion, Latest: e.Version, Changelog: e.Changelog}
		pv, err := c.PreviewMarketplacePlugin(ctx, e.SourceID, e.ID)
		if err != nil {
			o.Error = err.Error()
		} else {
			o.AddedAbilities, o.RemovedAbilities, o.AddedHosts, o.RemovedHosts = pv.AddedAbilities, pv.RemovedAbilities, pv.AddedHosts, pv.RemovedHosts
		}
		out = append(out, o)
	}
	return out
}

func runPluginsOutdated(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var exitFlag *bool
	r, code, ok := newMarketplaceRun(prog, "outdated", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		exitFlag = fs.Bool("exit-code", false, "exit with 1 when an update is waiting or a source could not be checked")
		fs.Usage = func() {
			_, _ = fmt.Fprintf(stderr, "Usage:\n  %s plugins outdated [--json] [--exit-code] [flags]   installed plugins with a newer signed listing\n", prog)
		}
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	cat, err := r.client.MarketplaceCatalog(ctx)
	if err != nil {
		return r.fail(stdout, stderr, "plugins outdated", err)
	}
	list := outdatedPlugins(ctx, r.client, cat.Entries)
	rc := writeScheduledTaskResult(stdout, stderr, r.of, list, func() {
		if len(list) == 0 {
			_, _ = fmt.Fprintln(stdout, "no plugin updates waiting")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "NAME\tINSTALLED\tLATEST\tNEW ABILITIES\tNEW HOSTS")
		for _, o := range list {
			abilities, hosts := joinOrNone(o.AddedAbilities), joinOrNone(o.AddedHosts)
			if o.Error != "" {
				abilities, hosts = "unknown", "unknown"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", o.Name, o.Installed, o.Latest, abilities, hosts)
		}
		_ = tw.Flush()
		for _, o := range list {
			if o.Error != "" {
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", o.Name, o.Error)
			}
		}
		_, _ = fmt.Fprintf(stdout, "review one: %[1]s plugins marketplace info NAME; update those that ask for nothing new: %[1]s plugins update --all --yes\n", prog)
	})
	printMarketplaceSources(stderr, cat.Sources, true)
	unchecked := slices.ContainsFunc(cat.Sources, sourceUnread)
	if rc == exitOK && *exitFlag && (len(list) > 0 || unchecked) {
		return exitCheckFailed
	}
	return rc
}
