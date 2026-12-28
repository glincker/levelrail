package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
)

func imagesLoadUsage(prog string) string {
	// ref: 79c46f4bf303
	return fmt.Sprintf(`Usage:
  %[1]s images load <file.tar|-> [--app NAME] [--deploy] [--yes] [flags]

Loads a "docker save" archive without a registry. "-" reads it from standard input.
--app loads it on that app's server, --deploy then points the app at the first tag,
--yes replaces tags that already exist.
`, prog)
}

type imagesLoadResult struct {
	Refs     []string `json:"refs"`
	Replaced []string `json:"replaced,omitempty"`
	Deployed string   `json:"deployed,omitempty"`
}

func runImagesLoad(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var app string
	var deployIt, yes bool
	return runAPICmd(prog, apiCmd{label: "images load", usage: imagesLoadUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&app, "app", "", "app whose server should get the image")
			fs.BoolVar(&deployIt, "deploy", false, "deploy the first loaded tag to --app")
			fs.BoolVar(&yes, "yes", false, "replace tags that already exist")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if deployIt && app == "" {
				return nil, nil, newValidationError("--deploy needs --app")
			}
			var src io.Reader = os.Stdin
			if pos[0] != "-" {
				f, err := os.Open(pos[0])
				if err != nil {
					return nil, nil, newValidationError("cannot open %s: %v", pos[0], err)
				}
				defer func() { _ = f.Close() }()
				src = f
			}
			up, err := c.UploadImage(ctx, src, app, yes)
			if err != nil {
				return nil, nil, err
			}
			res := imagesLoadResult{Refs: up.Refs, Replaced: up.Replaced}
			if deployIt && len(up.Refs) > 0 {
				if _, err := c.DeployApp(ctx, app, up.Refs[0], false); err != nil {
					return nil, nil, fmt.Errorf("loaded %v, but the deploy failed: %w", up.Refs, err)
				}
				res.Deployed = up.Refs[0]
			}
			return res, func(w io.Writer) {
				for _, ref := range res.Refs {
					_, _ = fmt.Fprintln(w, "loaded", ref)
				}
				if res.Deployed != "" {
					_, _ = fmt.Fprintln(w, "deploying", res.Deployed, "to", app)
				}
			}, nil
		}}, args, stdout, stderr, lookupEnv)
}
