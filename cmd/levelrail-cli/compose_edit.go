package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

// runComposeEdit changes a stack's compose file in place and deploys it, refusing a stale base.
func runComposeEdit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6afd30087e80
	var file string
	var yes bool
	var policy composePolicyFlags
	cmd, code, ok := parseComposeCmd(prog, "compose edit", "compose edit <app> [-f compose.yaml] [--yes] "+composePolicyUsage, args, 1, stderr, lookupEnv, func(fs *flag.FlagSet) {
		policy.register(fs)
		fs.StringVar(&file, "f", "", "use this edited file instead of opening $VISUAL or $EDITOR")
		fs.StringVar(&file, "file", "", "alias for -f")
		fs.BoolVar(&yes, "yes", false, "deploy without asking")
	})
	if !ok {
		return code
	}
	app, ctx := cmd.args[0], context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, cmd.json, fmt.Errorf("compose edit %q: %w", app, err))
	}
	if err := policy.validate(); err != nil {
		return fail(err)
	}
	revs, err := cmd.client.ListComposeRevisions(ctx, app)
	if err != nil {
		return fail(err)
	}
	if len(revs) == 0 {
		return fail(newValidationError("this app has no compose file to edit"))
	}
	base, err := cmd.client.GetComposeRevision(ctx, app, revs[0].Revision)
	if err != nil {
		return fail(err)
	}
	var edited string
	if file != "" {
		data, readErr := readComposeFile(file)
		if readErr != nil {
			return fail(readErr)
		}
		edited = string(data)
	} else if edited, err = editInTempFile(pickEditor(lookupEnv), base.Compose); err != nil {
		return fail(err)
	}
	if strings.TrimSpace(edited) == "" {
		return fail(newValidationError("the file is empty, nothing deployed"))
	}
	if strings.TrimSpace(edited) == strings.TrimSpace(base.Compose) {
		_, _ = fmt.Fprintln(stderr, "no changes, nothing deployed")
		return exitOK
	}
	if !yes {
		if err := confirmYes(stderr, fmt.Sprintf("Deploy this change to %q (from revision %d)?", app, base.Revision)); err != nil {
			return fail(newValidationError("nothing deployed: %v", err))
		}
	}
	res, err := cmd.client.EditCompose(policy.context(ctx), app, []byte(edited), base.Profiles, base.Revision)
	if err != nil {
		return fail(err)
	}
	for _, n := range res.Notices {
		if n.Level == "warning" {
			_, _ = fmt.Fprintf(stderr, "warning: %s\n", n.Message)
		}
	}
	return renderCompose(stdout, stderr, cmd, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s: deployed revision %d (undo with: %s compose rollback %s)\n", res.AppID, res.Revision, prog, res.AppID)
	})
}
