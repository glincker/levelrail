package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAdoptFolders(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 11f998d9df28
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		_, _ = fmt.Fprint(stderr, importAdoptUsage(prog))
		return exitUsage
	}
	fs := flag.NewFlagSet(prog+" import adopt folders", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importAdoptUsage(prog)) }
	apiURL := fs.String("api-url", "", "control plane API base URL")
	profile := fs.String("profile", "", "named credentials profile for the control plane")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage
	}
	scan, err := apiClientFromFlags(prog, *apiURL, "", *profile, lookupEnv).AdoptFolders(context.Background(), args[0])
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("adopt folders: %w", err))
	}
	if *jsonOut {
		return emitJSON(stdout, stderr, scan)
	}
	_, _ = fmt.Fprintf(stdout, "%d compose projects under %s\n", len(scan.Projects), scan.Root)
	for _, p := range scan.Projects {
		printAdoptFolderProject(stdout, p)
	}
	if scan.Truncated {
		_, _ = fmt.Fprintln(stdout, "\nThe scan stopped at its size limit; point at a narrower folder.")
	}
	return exitOK
}

func printAdoptFolderProject(w io.Writer, p apiclient.AdoptFolderProject) {
	state := "ready"
	switch {
	case len(p.Blockers) > 0:
		state = "blocked"
	case p.Running:
		state = "still running, stop it first"
	}
	_, _ = fmt.Fprintf(w, "\n%s -> app %s  (%s)\n  %s\n", p.Name, p.AppName, state, p.Path)
	for _, s := range p.Services {
		_, _ = fmt.Fprintf(w, "  service %s  %s\n", s.Name, s.Image)
	}
	for _, v := range p.Volumes {
		switch {
		case v.Kind == "reuse":
			_, _ = fmt.Fprintf(w, "  keeps folder %s -> %s\n", v.Source, v.Target)
		case v.Missing:
			_, _ = fmt.Fprintf(w, "  volume %s not found, %s starts empty\n", v.Source, v.Target)
		default:
			_, _ = fmt.Fprintf(w, "  copies volume %s -> %s\n", v.Source, v.Dest)
		}
	}
	for _, e := range p.Env {
		mark := ""
		if e.Secret {
			mark = " (looks secret)"
		}
		_, _ = fmt.Fprintf(w, "  env %s%s\n", e.Name, mark)
	}
	for _, n := range p.Blockers {
		_, _ = fmt.Fprintf(w, "  blocker: %s [%s]\n", n.Message, n.Subject)
	}
	for _, n := range p.Warnings {
		_, _ = fmt.Fprintf(w, "  will not carry over or needs care: %s [%s]\n", n.Message, n.Subject)
	}
}

func runAdoptMove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) < 2 || args[0] == "" || args[0][0] == '-' || args[1] == "" || args[1][0] == '-' {
		_, _ = fmt.Fprint(stderr, importAdoptUsage(prog))
		return exitUsage
	}
	fs := flag.NewFlagSet(prog+" import adopt move", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importAdoptUsage(prog)) }
	apiURL := fs.String("api-url", "", "control plane API base URL")
	profile := fs.String("profile", "", "named credentials profile for the control plane")
	jsonOut := fs.Bool("json", false, "print JSON")
	name := fs.String("name", "", "app name (default: from the project)")
	yes := fs.Bool("yes", false, "apply after reviewing the preview")
	if err := fs.Parse(args[2:]); err != nil {
		return exitUsage
	}
	client := apiClientFromFlags(prog, *apiURL, "", *profile, lookupEnv)
	root, project := args[0], args[1]
	if !*yes {
		scan, err := client.AdoptFolders(context.Background(), root)
		if err != nil {
			return reportError(stdout, stderr, *jsonOut, fmt.Errorf("adopt folders: %w", err))
		}
		for _, p := range scan.Projects {
			if p.Name == project || p.Path == project {
				printAdoptFolderProject(stdout, p)
				_, _ = fmt.Fprintln(stderr, "\nNothing was changed. Run again with --yes to move it in.")
				return exitUsage
			}
		}
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("no compose project %q under %s", project, root))
	}
	path, err := adoptProjectPath(context.Background(), client, root, project)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, err)
	}
	res, err := client.ApplyAdoptFolder(context.Background(), apiclient.AdoptFolderApply{Path: root, Project: path, Name: *name, Confirm: true})
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("adopt move: %w", err))
	}
	if *jsonOut {
		return emitJSON(stdout, stderr, res)
	}
	_, _ = fmt.Fprintf(stdout, "Created %s (stopped). Check it, then start it.\n", res.App)
	for _, v := range res.Volumes {
		_, _ = fmt.Fprintf(stdout, "  %s %s -> %s %s\n", v.Status, v.Source, v.Dest, v.Error)
	}
	return exitOK
}

// adoptProjectPath resolves a project name from the list to its folder.
func adoptProjectPath(ctx context.Context, client *apiclient.Client, root, project string) (string, error) {
	scan, err := client.AdoptFolders(ctx, root)
	if err != nil {
		return "", fmt.Errorf("adopt folders: %w", err)
	}
	var found []string
	for _, p := range scan.Projects {
		if p.Name == project || p.Path == project {
			found = append(found, p.Path)
		}
	}
	if len(found) != 1 {
		return "", fmt.Errorf("%d compose projects match %q under %s, pass the project folder", len(found), project, root)
	}
	return found[0], nil
}
