package main

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runPipelinesRetention shows or sets a project's artifact limits. Changing one flag keeps the other as it is.
func runPipelinesRetention(c *pipelineCmd, args []string, lookupEnv func(string) (string, bool)) int {
	// ref: 92ffa717e385
	runs := c.fs.Int("keep-runs", -1, "keep the artifacts of the newest N runs, 0 for no limit")
	days := c.fs.Int("keep-days", -1, "keep artifacts for N days, 0 for no limit")
	dropOwn := c.fs.Bool("clear", false, "drop the project's own limits so the global defaults apply")
	client, pos, of, jsonOut, code, ok := c.parse(args, 1, 1, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	if *dropOwn {
		if err := client.ClearArtifactRetention(ctx, pos[0]); err != nil {
			return reportError(c.stdout, c.stderr, jsonOut, err)
		}
		return c.write(of, map[string]string{"cleared": pos[0]}, func() {
			_, _ = fmt.Fprintf(c.stdout, "project %q follows the global artifact retention again\n", pos[0])
		})
	}
	cur, err := client.GetArtifactRetention(ctx, pos[0])
	if err != nil {
		return reportError(c.stdout, c.stderr, jsonOut, err)
	}
	if *runs >= 0 || *days >= 0 {
		next := apiclient.ArtifactRetentionResource{KeepRuns: cur.KeepRuns, KeepDays: cur.KeepDays}
		if *runs >= 0 {
			next.KeepRuns = *runs
		}
		if *days >= 0 {
			next.KeepDays = *days
		}
		if cur, err = client.SetArtifactRetention(ctx, pos[0], next.KeepRuns, next.KeepDays); err != nil {
			return reportError(c.stdout, c.stderr, jsonOut, err)
		}
	}
	return c.write(of, cur, func() {
		source := "global defaults"
		if cur.Own {
			source = "project limits"
		}
		_, _ = fmt.Fprintf(c.stdout, "%s: keep the newest %d runs, %d days (%s, 0 means no limit)\n", pos[0], cur.KeepRuns, cur.KeepDays, source)
	})
}
