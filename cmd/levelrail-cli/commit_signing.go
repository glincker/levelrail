package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runCommitSigning shows or sets an app's signed-commit policy.
func runCommitSigning(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "show" && args[0] != "set") {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s commit-signing show <app>\n  %[1]s commit-signing set <app> [--require] [--keys-file FILE]\n\nOnly commits signed by a key in the file (authorized_keys format) deploy while --require is on. Off by default.\n", prog)
		return exitUsage
	}
	fs, tokenP, apiURLP, profileP, jsonOutP, _, _ := apiFlagSet(prog, "commit-signing "+args[0], "print the policy as JSON", stderr)
	require := fs.Bool("require", false, "only deploy commits signed by an allowed key")
	keysFile := fs.String("keys-file", "", "file of allowed SSH public keys, one per line (authorized_keys format)")
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args[1:])); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	app, ok := requireOneArg(fs, stderr, prog, "commit-signing "+args[0], "app")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, *apiURLP, *tokenP, *profileP, lookupEnv)
	ctx := context.Background()
	var res apiclient.CommitSigningResource
	var err error
	if args[0] == "show" {
		res, err = client.GetCommitSigning(ctx, app)
	} else {
		in := apiclient.CommitSigningResource{Required: *require}
		if *keysFile != "" {
			data, rerr := os.ReadFile(*keysFile) //nolint:gosec // operator-chosen path
			if rerr != nil {
				return reportError(stdout, stderr, *jsonOutP, rerr)
			}
			for _, l := range strings.Split(string(data), "\n") {
				if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
					in.AllowedKeys = append(in.AllowedKeys, l)
				}
			}
		}
		res, err = client.PutCommitSigning(ctx, app, in)
	}
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("commit signing for %q: %w", app, err))
	}
	_, _ = fmt.Fprintf(stdout, "app %q: require signed commits=%t, allowed keys=%d\n", app, res.Required, len(res.AllowedKeys))
	return exitOK
}
