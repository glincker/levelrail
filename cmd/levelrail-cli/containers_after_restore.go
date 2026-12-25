package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func containersAfterRestoreUsage(prog string) string {
	// ref: 515e35685ee0
	return fmt.Sprintf(`Usage:
  %[1]s containers after-restore [list] [flags]                          containers a restored backup does not know
  %[1]s containers after-restore keep <name> [--server <id>] [flags]     never clean this container up
  %[1]s containers after-restore keep --all [flags]                      keep everything still undecided
  %[1]s containers after-restore take-back <name> [--yes] [flags]        create the app again with its image, port and volumes
  %[1]s containers after-restore remove <name> --confirm <name> [flags]  delete the container for good, its named volumes stay
  %[1]s containers after-restore done [flags]                            close the review, normal clean up starts again

After a restore nothing is cleaned up until the review is closed. take-back
shows its plan and changes nothing without --yes. The new app replaces the
running container, and values of variables are never read out of it, so give
each one with --env or --secret, or leave it out on purpose with --skip-env.
`, prog)
}

// runContainersAfterRestore dispatches "containers after-restore".
func runContainersAfterRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	sub, rest := "list", args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub, rest = args[0], args[1:]
	}
	c := afterRestoreCmd{prog: prog, stdout: stdout, stderr: stderr, lookupEnv: lookupEnv}
	switch sub {
	case "list":
		return c.list(rest)
	case "keep":
		return c.keep(rest)
	case "take-back":
		return c.takeBack(rest)
	case "remove":
		return c.remove(rest)
	case "done":
		return c.done(rest)
	case "help":
		_, _ = fmt.Fprint(stdout, containersAfterRestoreUsage(prog))
		return exitOK
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown containers after-restore subcommand %q\n\n%s", prog, sub, containersAfterRestoreUsage(prog))
	return exitUsage
}

type afterRestoreCmd struct {
	prog           string
	stdout, stderr io.Writer
	lookupEnv      func(string) (string, bool)
}

func (c afterRestoreCmd) flags(label string) (*flag.FlagSet, apiFlagPtrs) {
	fs, token, apiURL, profile, jsonOut, output, query := apiFlagSet(c.prog, "containers after-restore "+label, "print the result as JSON to stdout and nothing else", c.stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(c.stderr, containersAfterRestoreUsage(c.prog)+"\nFlags:\n")
		fs.PrintDefaults()
	}
	return fs, apiFlagPtrs{token, apiURL, profile, jsonOut, output, query}
}

func (c afterRestoreCmd) print(of outputFlags, data any, human func()) int {
	if err := renderResult(c.stdout, of.Format, of.Query, data, human); err != nil {
		_, _ = fmt.Fprintln(c.stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func (c afterRestoreCmd) list(args []string) int {
	fs, ptrs := c.flags("list")
	client, jsonOut, of, code, ok := parseListClient(fs, args, ptrs, c.prog, c.stderr, c.lookupEnv)
	if !ok {
		return code
	}
	rev, err := client.GetAfterRestore(context.Background())
	if err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("list containers after the restore: %w", err))
	}
	return c.print(of, rev, func() { printAfterRestore(c.stdout, c.prog, rev) })
}

func (c afterRestoreCmd) keep(args []string) int {
	fs, ptrs := c.flags("keep")
	server := fs.String("server", "", "server id, needed when two servers run a container with this name (local for this server)")
	all := fs.Bool("all", false, "keep every container that is still undecided")
	client, jsonOut, of, code, ok := parseListClient(fs, args, ptrs, c.prog, c.stderr, c.lookupEnv)
	if !ok {
		return code
	}
	if *all == (fs.NArg() == 1) || fs.NArg() > 1 {
		return reportError(c.stdout, c.stderr, jsonOut, newValidationError("%s", "name one container, or pass --all"))
	}
	ctx := context.Background()
	rev, err := client.GetAfterRestore(ctx)
	if err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("list containers after the restore: %w", err))
	}
	refs := []apiclient.AfterRestoreRef{}
	if *all {
		for _, it := range rev.Items {
			if !it.Kept {
				refs = append(refs, afterRestoreRef(it))
			}
		}
	} else {
		it, err := findAfterRestore(rev, fs.Arg(0), *server)
		if err != nil {
			return reportError(c.stdout, c.stderr, jsonOut, err)
		}
		refs = append(refs, afterRestoreRef(it))
	}
	if len(refs) > 0 {
		if err := client.KeepAfterRestore(ctx, refs); err != nil {
			return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("keep containers: %w", err))
		}
	}
	return c.print(of, map[string]any{"kept": refs}, func() {
		for _, ref := range refs {
			_, _ = fmt.Fprintf(c.stdout, "kept %s\n", ref.Name)
		}
		if len(refs) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "nothing is undecided")
		}
	})
}

type afterRestorePlan struct {
	App          string                        `json:"app"`
	Container    string                        `json:"container"`
	Server       string                        `json:"server"`
	Image        string                        `json:"image"`
	Port         int                           `json:"port"`
	Volumes      []apiclient.AppVolumeResource `json:"volumes"`
	Variables    []string                      `json:"variables"`
	MissingValue []string                      `json:"missing_values,omitempty"`
	Created      bool                          `json:"created"`
}

func (c afterRestoreCmd) takeBack(args []string) int {
	fs, ptrs := c.flags("take-back")
	server := fs.String("server", "", "server id, needed when two servers run a container with this name (local for this server)")
	port := fs.Int("port", 0, "port the app listens on (default: the first port of the container)")
	yes := fs.Bool("yes", false, "create the app, which replaces the running container")
	var env, secret, skip repeatedFlag
	fs.Var(&env, "env", "variable as KEY=VALUE, repeatable")
	fs.Var(&secret, "secret", "secret variable as KEY=VALUE, repeatable")
	fs.Var(&skip, "skip-env", "variable the new app does not need, repeatable")
	client, name, jsonOut, of, code, ok := parseSingleArgClient(fs, args, ptrs, c.stderr, singleArgCmd{c.prog, "containers after-restore take-back", "container name"}, c.lookupEnv)
	if !ok {
		return code
	}
	fail := func(err error) int { return reportError(c.stdout, c.stderr, jsonOut, err) }
	ctx := context.Background()
	rev, err := client.GetAfterRestore(ctx)
	if err != nil {
		return fail(fmt.Errorf("list containers after the restore: %w", err))
	}
	it, err := findAfterRestore(rev, name, *server)
	if err != nil {
		return fail(err)
	}
	app, err := takeBackApp(it, *port)
	if err != nil {
		return fail(err)
	}
	if app.Env, err = keyValues(env); err != nil {
		return fail(err)
	}
	if app.Secrets, err = keyValues(secret); err != nil {
		return fail(err)
	}
	plan := afterRestorePlan{App: app.Name, Container: it.Name, Server: afterRestoreServer(it.ServerID), Image: app.Image, Port: app.Port, Volumes: app.Volumes, Variables: it.VariableNames}
	for _, k := range it.VariableNames {
		_, plain := app.Env[k]
		_, sealed := app.Secrets[k]
		if !plain && !sealed && !slices.Contains(skip, k) {
			plan.MissingValue = append(plan.MissingValue, k)
		}
	}
	if *yes && len(plan.MissingValue) > 0 {
		return fail(newValidationError("nothing was created. Give a value for %s with --env or --secret, or leave it out with --skip-env", strings.Join(plan.MissingValue, ", ")))
	}
	if *yes {
		if _, err := client.CreateApp(ctx, app); err != nil {
			return fail(fmt.Errorf("take back %q: %w", app.Name, err))
		}
		plan.Created = true
	}
	return c.print(of, plan, func() { printTakeBack(c.stdout, plan) })
}

// takeBackApp is the app that stands for a held container, refused when something of it would be lost.
func takeBackApp(it apiclient.AfterRestoreItem, port int) (appResource, error) {
	if it.App == "" || !it.Main || it.Reason != "service_deleted" {
		return appResource{}, newValidationError("%q cannot be taken back, only the main container of an app the backup does not know can", it.Name)
	}
	if !it.DetailsKnown {
		return appResource{}, newValidationError("ports and volumes of %q could not be read, check its server and try again", it.Name)
	}
	if port == 0 && len(it.Ports) > 0 {
		port = it.Ports[0]
	}
	app := appResource{Name: it.App, Image: it.Image, Port: port, NodeID: it.ServerID}
	for _, v := range it.Volumes {
		logical, ok := strings.CutPrefix(v.Source, "app-"+it.App+"-")
		if v.Type != "volume" || !ok {
			return appResource{}, newValidationError("%s:%s is not a volume of this app, take it back in the dashboard and add the mount there", v.Source, v.Target)
		}
		app.Volumes = append(app.Volumes, apiclient.AppVolumeResource{Name: logical, ContainerPath: v.Target})
	}
	return app, nil
}

func keyValues(pairs []string) (map[string]string, error) {
	out := make(map[string]string, len(pairs))
	for _, p := range pairs {
		k, v, ok := strings.Cut(p, "=")
		if !ok || k == "" {
			// The text may hold a value, so it is not repeated.
			return nil, newValidationError("%s", "variables are given as KEY=VALUE")
		}
		out[k] = v
	}
	return out, nil
}

func printTakeBack(out io.Writer, p afterRestorePlan) {
	if p.Created {
		_, _ = fmt.Fprintf(out, "app %q created, it replaces the container %s\n", p.App, p.Container)
		return
	}
	_, _ = fmt.Fprintf(out, "take back %s on server %s as app %q\n  image  %s\n  port   %d\n", p.Container, p.Server, p.App, p.Image, p.Port)
	for _, v := range p.Volumes {
		_, _ = fmt.Fprintf(out, "  volume %s:%s\n", v.Name, v.ContainerPath)
	}
	if len(p.MissingValue) > 0 {
		_, _ = fmt.Fprintf(out, "  values needed: %s\n", strings.Join(p.MissingValue, ", "))
	}
	if p.Server != "local" {
		_, _ = fmt.Fprintln(out, "variable names can only be read on this server, check them on the other server first")
	}
	_, _ = fmt.Fprintln(out, "nothing was created. The new app replaces the running container, add --yes to go on")
}

func (c afterRestoreCmd) remove(args []string) int {
	fs, ptrs := c.flags("remove")
	server := fs.String("server", "", "server id, needed when two servers run a container with this name (local for this server)")
	confirm := fs.String("confirm", "", "repeat the container name to delete it")
	client, name, jsonOut, of, code, ok := parseSingleArgClient(fs, args, ptrs, c.stderr, singleArgCmd{c.prog, "containers after-restore remove", "container name"}, c.lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	rev, err := client.GetAfterRestore(ctx)
	if err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("list containers after the restore: %w", err))
	}
	it, err := findAfterRestore(rev, name, *server)
	if err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, err)
	}
	if *confirm != name {
		if !jsonOut {
			printAfterRestoreRows(c.stdout, []apiclient.AfterRestoreItem{it})
		}
		return reportError(c.stdout, c.stderr, jsonOut, newValidationError("nothing was removed. This deletes the container for good, repeat its name to go on: --confirm %s", name))
	}
	if err := client.RemoveAfterRestore(ctx, afterRestoreRef(it), *confirm); err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("remove container %q: %w", name, err))
	}
	return c.print(of, map[string]string{"status": "removed", "container": name}, func() {
		_, _ = fmt.Fprintf(c.stdout, "container %q removed, its named volumes are still there\n", name)
	})
}

func (c afterRestoreCmd) done(args []string) int {
	fs, ptrs := c.flags("done")
	client, jsonOut, of, code, ok := parseListClient(fs, args, ptrs, c.prog, c.stderr, c.lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	rev, err := client.GetAfterRestore(ctx)
	if err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("list containers after the restore: %w", err))
	}
	if rev, err = client.FinishAfterRestore(ctx, rev.ReviewID); err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, fmt.Errorf("close the review: %w", err))
	}
	return c.print(of, rev, func() {
		_, _ = fmt.Fprintln(c.stdout, "review closed, normal clean up starts again and never touches what you kept")
	})
}

func afterRestoreRef(it apiclient.AfterRestoreItem) apiclient.AfterRestoreRef {
	return apiclient.AfterRestoreRef{ServerID: it.ServerID, Name: it.Name, ContainerID: it.ContainerID}
}

// findAfterRestore refuses to guess between two servers.
func findAfterRestore(rev apiclient.AfterRestoreReview, name, server string) (apiclient.AfterRestoreItem, error) {
	var found []apiclient.AfterRestoreItem
	for _, it := range rev.Items {
		if it.Name == name && (server == "" || server == afterRestoreServer(it.ServerID)) {
			found = append(found, it)
		}
	}
	switch len(found) {
	case 0:
		return apiclient.AfterRestoreItem{}, newValidationError("no container %q in the review", name)
	case 1:
		return found[0], nil
	}
	return apiclient.AfterRestoreItem{}, newValidationError("%d servers run a container named %q, add --server", len(found), name)
}

func afterRestoreServer(id string) string {
	if id == "" {
		return "local"
	}
	return id
}

func printAfterRestore(out io.Writer, prog string, rev apiclient.AfterRestoreReview) {
	switch rev.State {
	case "":
		_, _ = fmt.Fprintln(out, "no restore is waiting for a review")
		return
	case "closed":
		_, _ = fmt.Fprintln(out, "the review is closed, clean up runs normally")
	case "unreadable":
		_, _ = fmt.Fprintf(out, "the restore marker cannot be read, nothing is removed: %s\n", rev.Problem)
	default:
		backup := "an unknown time"
		if rev.BackupAt != nil {
			backup = rev.BackupAt.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(out, "the database was restored from a backup of %s, nothing is removed until you decide (%d undecided)\n", backup, rev.Undecided)
	}
	if len(rev.Items) > 0 {
		printAfterRestoreRows(out, rev.Items)
	}
	for _, id := range rev.Unreachable {
		_, _ = fmt.Fprintf(out, "server %s did not answer, its containers are not listed\n", id)
	}
	for _, m := range rev.EndedMoves {
		state := "it was not left stopped"
		if m.Stopped {
			state = "it stays stopped until somebody starts it"
		}
		_, _ = fmt.Fprintf(out, "the restore ended the move of %s %s from %s to %s, %s\n", m.Kind, m.Name, afterRestoreServer(m.FromServerID), afterRestoreServer(m.ToServerID), state)
	}
	if rev.State != "closed" && rev.Undecided == 0 && len(rev.Unreachable) == 0 {
		_, _ = fmt.Fprintf(out, "everything is decided, close the review with: %s containers after-restore done\n", prog)
	}
}

func printAfterRestoreRows(out io.Writer, items []apiclient.AfterRestoreItem) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tSERVER\tIMAGE\tCREATED\tVOLUMES\tDECISION")
	for _, it := range items {
		created, volumes, decision := "unknown", "unknown", "undecided"
		if it.CreatedAt != nil {
			created = it.CreatedAt.Format(time.RFC3339)
		}
		if it.DetailsKnown {
			sources := make([]string, 0, len(it.Volumes))
			for _, v := range it.Volumes {
				sources = append(sources, v.Source+":"+v.Target)
			}
			if volumes = strings.Join(sources, ", "); volumes == "" {
				volumes = "none"
			}
		}
		if it.Kept {
			decision = "kept"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", it.Name, afterRestoreServer(it.ServerID), it.Image, created, volumes, decision)
	}
	_ = tw.Flush()
}
