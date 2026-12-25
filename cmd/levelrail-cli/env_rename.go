package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

type envRenameResult struct {
	App     string `json:"app"`
	From    string `json:"from"`
	To      string `json:"to"`
	Renamed bool   `json:"renamed"`
	Applied bool   `json:"applied"`
}

func runAppsEnvRename(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps env rename", "print the result as JSON", stderr)
	var appFlag string
	var overwriteLocked, apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so the new name takes effect")
	fs.StringVar(&appFlag, "app", "", "app name (alternative to the positional <name>)")
	fs.BoolVar(&overwriteLocked, "overwrite-locked", false, "also rename a locked secret; it stays locked under the new name")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s apps env rename <name> <OLD> <NEW> [flags]\n  %[1]s apps env rename <OLD> <NEW> --app <name> [flags]\n\nRenames one variable, secret or vault reference and keeps its value. The\nvalue is moved by the server and never printed. The running app keeps the\nold name until its next restart or deploy.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if appFlag != "" {
		rest = append([]string{appFlag}, rest...)
	}
	if len(rest) != 3 {
		_, _ = fmt.Fprintf(stderr, "%s: apps env rename needs an app, the OLD name and the NEW name\n", prog)
		return exitUsage
	}
	name, from, to := rest[0], rest[1], rest[2]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	req := apiclient.EnvApplyRequest{Rename: map[string]string{from: to}, OverwriteLocked: overwriteLocked}
	ctx := context.Background()
	if _, err := client.ApplyAppEnv(ctx, name, req); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rename %s to %s on app %q: %w", from, to, name, err))
	}
	res := envRenameResult{App: name, From: from, To: to, Renamed: true}
	msg, code := "", exitOK
	if apply {
		msg, res.Applied, code = restartAfterWrite(ctx, client, prog, name, "", stderr)
	}
	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s on %s is now %s\n", from, name, to)
		switch {
		case msg != "":
			_, _ = fmt.Fprintln(stdout, msg)
		case !apply:
			_, _ = fmt.Fprintf(stdout, "Restart the app to apply it: %s (or pass --apply)\n", applyCommand(ctx, client, prog, name))
		}
	}); rc != exitOK {
		return rc
	}
	return code
}
