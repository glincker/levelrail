package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func importAdoptUsage(prog string) string {
	// ref: 0acb87f945af
	return fmt.Sprintf(`usage: %[1]s import adopt discover [name] [flags]
       %[1]s import adopt folders <path> [flags]
       %[1]s import adopt move <path> <project> --yes [--name app] [flags]
       %[1]s import adopt in-place [--dry-run=false] [--move-back <app> --out dir] [flags]

Lists containers on the control plane's Docker host that are not managed here,
and previews what adopting them would involve. Read only: nothing is changed.
Environment values are never returned, only names.

With a name (a container or compose project) the full preview is printed.

folders lists the compose projects in a folder on the server. move creates one
of them as a stopped app and copies its volumes; the source is never changed.
Stop the original stack first. Instance admin only. move exits 1 when a
volume copy fails.

in-place prints the plan by default and changes nothing. With --dry-run=false it
records the running stacks without restarting them and reports restarts, ports
and volumes. --move-back writes a plain compose export of an adopted stack.

flags:
  --api-url   control plane API base URL
  --profile   named credentials profile for the control plane
  --json      print JSON
`, prog)
}

// runImportAdopt implements "import adopt discover".
func runImportAdopt(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, importAdoptUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	switch args[0] {
	case "folders":
		return runAdoptFolders(prog, args[1:], stdout, stderr, lookupEnv)
	case "move":
		return runAdoptMove(prog, args[1:], stdout, stderr, lookupEnv)
	case "in-place":
		return runAdoptInPlace(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if args[0] != "discover" {
		_, _ = fmt.Fprintf(stderr, "%s: unknown adopt command %q\n%s", prog, args[0], importAdoptUsage(prog))
		return exitUsage
	}
	rest, name := args[1:], ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		name, rest = rest[0], rest[1:]
	}
	fs := flag.NewFlagSet(prog+" import adopt discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importAdoptUsage(prog)) }
	apiURL := fs.String("api-url", "", "control plane API base URL")
	profile := fs.String("profile", "", "named credentials profile for the control plane")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(rest); err != nil {
		return exitUsage
	}
	rep, err := apiClientFromFlags(prog, *apiURL, "", *profile, lookupEnv).AdoptDiscovery(context.Background())
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("adopt discovery: %w", err))
	}
	if name != "" {
		var found []apiclient.AdoptCandidate
		for _, c := range rep.Candidates {
			if c.Name == name {
				found = append(found, c)
			}
		}
		if len(found) == 0 {
			return reportError(stdout, stderr, *jsonOut, fmt.Errorf("no unmanaged container or compose project named %q", name))
		}
		rep.Candidates = found
	}
	if *jsonOut {
		return printJSONOrFail(stdout, stderr, rep)
	}
	if name == "" {
		printAdoptList(stdout, prog, rep)
		return exitOK
	}
	for _, c := range rep.Candidates {
		printAdoptCandidate(stdout, c)
	}
	return exitOK
}

// adoptGroups is the listing order; "" holds candidates from a server that suggests nothing.
var adoptGroups = []struct{ choice, title string }{
	{"manage", "Manage"}, {"watch", "Watch"}, {"ignore", "Ignore"}, {"", "Not classified"},
}

func printAdoptList(w io.Writer, prog string, rep apiclient.AdoptReport) {
	_, _ = fmt.Fprintf(w, "%d unmanaged, %d managed containers excluded\n", len(rep.Candidates), rep.Managed)
	for _, g := range adoptGroups {
		header := false
		for _, c := range rep.Candidates {
			if c.Suggestion != g.choice {
				continue
			}
			if !header {
				_, _ = fmt.Fprintf(w, "\n%s:\n", g.title)
				header = true
			}
			_, _ = fmt.Fprintf(w, "%-32s %-16s containers=%d cannot_carry=%d risks=%d unknowns=%d\n",
				c.Name, c.Kind, len(c.Containers), len(c.CannotCarry), len(c.Risks), len(c.Unknowns))
			_, _ = fmt.Fprintf(w, "  next: %s %s\n", prog, adoptNextCommand(c))
		}
	}
}

// adoptNextCommand claims what is worth managing and otherwise shows the preview.
func adoptNextCommand(c apiclient.AdoptCandidate) string {
	if c.Suggestion == "manage" && len(c.Containers) > 0 {
		return "containers claim " + c.Containers[0].Name
	}
	return "import adopt discover " + c.Name
}

func printAdoptCandidate(w io.Writer, c apiclient.AdoptCandidate) {
	_, _ = fmt.Fprintf(w, "%s (%s)\n", c.Name, c.Kind)
	for _, ct := range c.Containers {
		_, _ = fmt.Fprintf(w, "\n  %s  %s  %s  %s  restart=%s\n", ct.Name, ct.Image, ct.State, ct.Kind, ct.RestartPolicy)
		for _, p := range ct.Ports {
			published := "not published"
			if p.HostPort != 0 {
				published = fmt.Sprintf("published on %s:%d", p.HostIP, p.HostPort)
			}
			_, _ = fmt.Fprintf(w, "    port %d/%s %s\n", p.ContainerPort, p.Protocol, published)
		}
		for _, m := range ct.Mounts {
			from := m.Name
			if from == "" {
				from = m.Source
			}
			_, _ = fmt.Fprintf(w, "    %s %s -> %s\n", m.Type, from, m.Target)
		}
		if len(ct.Networks) > 0 {
			_, _ = fmt.Fprintf(w, "    networks %s\n", strings.Join(ct.Networks, ", "))
		}
		for _, e := range ct.Env {
			mark := ""
			if e.Secret {
				mark = " (looks secret)"
			}
			_, _ = fmt.Fprintf(w, "    env %s%s\n", e.Name, mark)
		}
	}
	_, _ = fmt.Fprintln(w, "\nWould create:")
	if len(c.WouldCreate) == 0 {
		_, _ = fmt.Fprintln(w, "  nothing, the workload could not be identified")
	}
	for _, r := range c.WouldCreate {
		_, _ = fmt.Fprintf(w, "  %s %s %s\n", r.Type, r.Name, r.Engine)
	}
	for _, s := range []struct {
		title string
		notes []apiclient.AdoptNote
	}{{"Cannot be carried over", c.CannotCarry}, {"Risks", c.Risks}, {"Unknown", c.Unknowns}} {
		if len(s.notes) == 0 {
			continue
		}
		_, _ = fmt.Fprintf(w, "%s:\n", s.title)
		for _, n := range s.notes {
			_, _ = fmt.Fprintf(w, "  %s [%s]\n", n.Message, n.Subject)
		}
	}
}
