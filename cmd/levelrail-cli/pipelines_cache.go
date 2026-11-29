package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func runPipelinesCache(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines cache", "print the result as JSON", stdout, stderr)
	doClear := c.fs.Bool("clear", false, "remove every step cache entry of the app")
	client, pos, of, jsonOut, code, ok := c.parse(args, 1, 1, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	if *doClear {
		res, err := client.ClearPipelineStepCache(ctx, pos[0])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear step cache of app %q: %w", pos[0], err))
		}
		return c.write(of, res, func() {
			_, _ = fmt.Fprintf(stdout, "removed %d entries (%d bytes) from the step cache of %s\n", res.Removed, res.FreedBytes, res.App)
		})
	}
	res, err := client.GetPipelineStepCache(ctx, pos[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read step cache of app %q: %w", pos[0], err))
	}
	return c.write(of, res, func() {
		if len(res.Entries) == 0 {
			_, _ = fmt.Fprintf(stdout, "no step cache entries for %s\n", res.App)
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "FAMILY\tKEY\tSIZE\tUPDATED")
		for _, e := range res.Entries {
			key := e.Key
			if len(key) > 12 {
				key = key[:12]
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", e.Family, key, e.SizeBytes, e.UpdatedAt)
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(stdout, "total %d bytes\n", res.TotalBytes)
	})
}
