package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/homeimport"
)

func importHomeUsage(prog, kind string) string {
	// ref: a0dfe23e9771
	label := map[string]string{"casaos": "CasaOS", "umbrel": "Umbrel"}[kind]
	return fmt.Sprintf(`usage: %[1]s import %[2]s <folder> [flags]

Reads %[3]s app folders (one app, or a folder of apps) and prints what moving
each one in would create: image, ports, volumes to attach, env and anything
that is not carried over. Dry run by default: nothing is created. Files in the
folder are only read, never executed, and links that leave the folder are refused.

--apply creates each app that has no blocker, after you confirm. Privileged
mode, devices, the Docker socket and host paths outside the data folders are
never applied. An app's own data folders become managed volumes. Apps that bind
a host folder are refused unless --allow-host-binds is set.

flags:
  --dry-run   print the report only (default)
  --apply     create the apps from the report
  --yes       skip the confirmation for --apply
  --allow-host-binds  apply apps that bind host folders (needs a token with the root ability)
  --name      app name to create instead of the folder id (one app folder only)
  --env       KEY=VALUE for a variable the source sets itself, repeatable
  --api-url   control plane API base URL (--apply only)
  --profile   named credentials profile (--apply only)
  --json      print JSON

env: APP_HOMEIMPORT_DATA_ROOTS (extra allowed data folders, colon separated),
APP_HOMEIMPORT_MAX_APPS, APP_HOMEIMPORT_MAX_FILE_BYTES
`, prog, kind, label)
}

// runImportHome implements "import casaos" and "import umbrel".
func runImportHome(prog, kind string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" import "+kind, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importHomeUsage(prog, kind)) }
	dry := fs.Bool("dry-run", false, "print the report only (default)")
	apply := fs.Bool("apply", false, "create the apps from the report")
	yes := fs.Bool("yes", false, "skip the confirmation for --apply")
	allowBinds := fs.Bool("allow-host-binds", false, "apply apps that bind host folders (needs the root ability)")
	apiURL := fs.String("api-url", "", "control plane API base URL")
	profile := fs.String("profile", "", "named credentials profile for the control plane")
	jsonOut := fs.Bool("json", false, "print JSON")
	name := fs.String("name", "", "app name to create instead of the folder id (one app folder only)")
	env := stringMapFlag{}
	fs.Var(env, "env", "KEY=VALUE for a variable the source sets itself, repeatable")
	pos, ok := parseInterleaved(fs, args, 1)
	if !ok || pos[0] == "" {
		fs.Usage()
		return exitUsage
	}
	if *dry && *apply {
		return reportError(stdout, stderr, *jsonOut, newValidationError("--dry-run and --apply cannot be used together"))
	}
	opt := homeimport.OptionsFromEnv()
	opt.Env = env
	rep, err := homeimport.Plan(homeimport.Kind(kind), pos[0], opt)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	if *name != "" {
		if len(rep.Apps) != 1 {
			return reportError(stdout, stderr, *jsonOut, newValidationError("--name needs a folder with exactly one app, found %d", len(rep.Apps)))
		}
		rep.Apps[0].Name = *name
	}
	if *jsonOut && !*apply {
		return printJSONOrFail(stdout, stderr, rep)
	}
	if !*jsonOut {
		printHomeReport(stdout, rep)
	}
	if !*apply {
		if !*jsonOut {
			_, _ = fmt.Fprintln(stderr, "\nDry run: nothing was created. Run again with --apply to create the apps.")
		}
		return exitOK
	}
	return applyHomeReport(prog, rep, *apiURL, *profile, *yes, *allowBinds, *jsonOut, stdout, stderr, lookupEnv)
}

func applyHomeReport(prog string, rep homeimport.Report, apiURL, profile string, yes, allowBinds, jsonOut bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	ready := 0
	var rooted []string
	for _, a := range rep.Apps {
		if a.Blocked {
			continue
		}
		ready++
		if a.NeedsRoot {
			rooted = append(rooted, a.Name+" ("+hostBindList(a)+")")
		}
	}
	if len(rooted) > 0 && !allowBinds {
		return reportError(stdout, stderr, jsonOut, newValidationError("nothing was created: these apps bind host folders, which needs a token with the root ability: %s. Use a root token with --allow-host-binds, or remove those mounts from the compose file", strings.Join(rooted, "; ")))
	}
	if ready == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("no app can be applied: every app has a blocker, see the report"))
	}
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Create %d app(s) from %s", ready, rep.Root), yes, "--yes"); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURL, "", profile, lookupEnv)
	type result struct {
		App      string `json:"app"`
		Revision int    `json:"revision,omitempty"`
		Error    string `json:"error,omitempty"`
		Skipped  bool   `json:"skipped,omitempty"`
	}
	results := make([]result, 0, len(rep.Apps))
	failed := false
	for _, a := range rep.Apps {
		if a.Blocked {
			results = append(results, result{App: a.Name, Skipped: true})
			continue
		}
		res, derr := client.DeployComposeStack(context.Background(), a.Name, a.ComposeYAML(), nil)
		if derr != nil {
			failed = true
			results = append(results, result{App: a.Name, Error: derr.Error()})
			continue
		}
		results = append(results, result{App: a.Name, Revision: res.Revision})
	}
	if jsonOut {
		code := printJSONOrFail(stdout, stderr, results)
		if failed && code == exitOK {
			return exitAPIError
		}
		return code
	}
	for _, r := range results {
		switch {
		case r.Skipped:
			_, _ = fmt.Fprintf(stdout, "skipped  %s (blocked)\n", r.App)
		case r.Error != "":
			_, _ = fmt.Fprintf(stdout, "failed   %s: %s\n", r.App, r.Error)
		default:
			_, _ = fmt.Fprintf(stdout, "created  %s (revision %d)\n", r.App, r.Revision)
		}
	}
	if failed {
		return exitAPIError
	}
	return exitOK
}

func hostBindList(a homeimport.AppReport) string {
	var out []string
	for _, s := range a.Services {
		for _, v := range s.Volumes {
			if v.NeedsRoot {
				out = append(out, v.Source+" -> "+v.Target)
			}
		}
	}
	return strings.Join(out, ", ")
}

func printHomeReport(w io.Writer, rep homeimport.Report) {
	_, _ = fmt.Fprintf(w, "%s folder %s: %d app(s)\n", rep.Kind, rep.Root, len(rep.Apps))
	for _, n := range rep.Notes {
		_, _ = fmt.Fprintf(w, "note: %s\n", n.Message)
	}
	for _, a := range rep.Apps {
		state := "ready"
		if a.Blocked {
			state = "blocked"
		}
		title := a.Title
		if title == "" {
			title = a.ID
		}
		_, _ = fmt.Fprintf(w, "\n%s (%s) [%s]\n", a.Name, title, state)
		if a.WebPort > 0 {
			_, _ = fmt.Fprintf(w, "  web port: %d\n", a.WebPort)
		}
		for _, s := range a.Services {
			_, _ = fmt.Fprintf(w, "  service %s  image %s\n", s.Name, s.Image)
			for _, p := range s.Ports {
				_, _ = fmt.Fprintf(w, "    port    %s\n", homePortLine(p))
			}
			for _, v := range s.Volumes {
				mark := "attach"
				if !v.Attach {
					mark = "skip  "
				} else if v.NeedsRoot {
					mark = "attach (needs root: host folder)"
				}
				_, _ = fmt.Fprintf(w, "    volume  %s %s -> %s\n", mark, v.Source, v.Target)
			}
			for _, e := range s.Env {
				if e.Secret {
					_, _ = fmt.Fprintf(w, "    env     %s (secret, value hidden)\n", e.Name)
				} else {
					_, _ = fmt.Fprintf(w, "    env     %s\n", e.Name)
				}
			}
		}
		for _, x := range a.Warnings {
			tag := "warning"
			if x.Blocker {
				tag = "blocker"
			}
			_, _ = fmt.Fprintf(w, "  %s: %s\n", tag, x.Message)
		}
	}
}

func homePortLine(p homeimport.PortReport) string {
	if p.Host > 0 {
		return fmt.Sprintf("%d -> %d/%s", p.Host, p.Container, p.Protocol)
	}
	return strings.TrimSpace(fmt.Sprintf("%d/%s", p.Container, p.Protocol))
}
