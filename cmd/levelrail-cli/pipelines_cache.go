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
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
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

// runPipelinesCacheVolumes lists job cache volumes, or evicts down to the
// configured cap. Without --apply the eviction is a dry run.
func runPipelinesCacheVolumes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newPipelineCmd(prog, "pipelines cache-volumes", "print the result as JSON", stdout, stderr)
	prune := c.fs.Bool("prune", false, "evict the oldest unused cache volumes until the total fits the cap")
	apply := c.fs.Bool("apply", false, "with --prune: really remove them (default is a dry run)")
	client, _, of, jsonOut, code, ok := c.parse(args, 0, 0, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	if *prune {
		res, err := client.PrunePipelineCacheVolumes(ctx, !*apply)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("prune job cache volumes: %w", err))
		}
		return c.write(of, res, func() {
			verb := "removed"
			if res.DryRun {
				verb = "would remove"
			}
			if res.LimitBytes <= 0 {
				_, _ = fmt.Fprintln(stdout, "no cache cap is set (pipelines.cache_volume_max_mb is 0), nothing to evict")
				return
			}
			for _, v := range res.Removed {
				_, _ = fmt.Fprintf(stdout, "%s %s (%d bytes)\n", verb, v.Name, v.SizeBytes)
			}
			_, _ = fmt.Fprintf(stdout, "%s %d volumes, %d bytes; total %d of %d bytes\n", verb, len(res.Removed), res.FreedBytes, res.TotalBytes, res.LimitBytes)
			if res.Over > 0 {
				_, _ = fmt.Fprintf(stdout, "still %d bytes over the cap: the rest are in use\n", res.Over)
			}
		})
	}
	res, err := client.ListPipelineCacheVolumes(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list job cache volumes: %w", err))
	}
	return c.write(of, res, func() {
		if len(res.Volumes) == 0 {
			_, _ = fmt.Fprintln(stdout, "no job cache volumes")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "VOLUME\tPR\tSIZE\tIN USE\tCREATED")
		for _, v := range res.Volumes {
			_, _ = fmt.Fprintf(tw, "%s\t%t\t%d\t%t\t%s\n", v.Name, v.PR, v.SizeBytes, v.InUse, v.CreatedAt)
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintf(stdout, "total %d bytes\n", res.TotalBytes)
	})
}
