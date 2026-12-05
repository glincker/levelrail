package main

import (
	"context"
	"fmt"
	"io"
)

func runPipelinesChecks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b67817b92db0
	c := newPipelineCmd(prog, "pipelines checks", "print the result as JSON", stdout, stderr)
	client, pos, of, jsonOut, code, ok := c.parse(args, 1, 1, lookupEnv)
	if !ok {
		return code
	}
	res, err := client.ListPipelineRequiredChecks(context.Background(), pos[0])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list check names of app %q: %w", pos[0], err))
	}
	return c.write(of, res, func() {
		if len(res.Checks) == 0 {
			_, _ = fmt.Fprintf(stdout, "no pipeline of %s reports pull request checks\n", pos[0])
		}
		for _, ch := range res.Checks {
			_, _ = fmt.Fprintln(stdout, ch.Name)
		}
		for _, w := range res.Warnings {
			_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
		}
	})
}
