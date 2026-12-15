package main

import (
	"flag"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runImagesProtect implements "images protect list|add|remove".
func runImagesProtect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 553212b3b237
	if len(args) == 0 || (args[0] != "list" && args[0] != "add" && args[0] != "remove") {
		return usageError(stderr, prog, "images protect takes list, add or remove")
	}
	verb := args[0]
	scope := "global"
	c, code, ok := parseImagesCall(prog, "images protect "+verb, args[1:], stderr, lookupEnv, func(fs *flag.FlagSet) {
		if verb != "list" {
			fs.StringVar(&scope, "scope", "global", "global, app:<name> or repo:<glob>")
		}
	})
	if !ok {
		return code
	}
	var res apiclient.ImageProtectedTagsResource
	var err error
	switch verb {
	case "list":
		res, err = c.client.ListImageProtectedTags(bg())
	default:
		if len(c.rest) != 1 {
			return usageError(stderr, prog, "images protect "+verb+" takes one tag glob")
		}
		rule := apiclient.ImageProtectedTag{Scope: scope, Pattern: c.rest[0]}
		if verb == "add" {
			res, err = c.client.AddImageProtectedTag(bg(), rule)
		} else {
			res, err = c.client.RemoveImageProtectedTag(bg(), rule)
		}
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("image protect %s: %w", verb, err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		if len(res.Rules) == 0 {
			_, _ = fmt.Fprintln(stdout, "no protected tags")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "SCOPE\tPATTERN")
		for _, r := range res.Rules {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", r.Scope, r.Pattern)
		}
		_ = tw.Flush()
	})
}
