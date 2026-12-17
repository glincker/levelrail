package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func runPipelinesEdit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 174d5bd635ab
	c := newPipelineCmd(prog, "pipelines edit", "print the new YAML and warnings as JSON", stdout, stderr)
	file := c.fs.String("file", "", "pipeline YAML file to edit (not rewritten)")
	var raw repeatFlag
	c.fs.Var(&raw, "op", `one edit as JSON, for example {"op":"add_need","job":"ship","need":"test"}; repeatable`)
	client, _, of, jsonOut, code, ok := c.parse(args, 0, 0, lookupEnv)
	if !ok {
		return code
	}
	if *file == "" || len(raw) == 0 {
		_, _ = fmt.Fprintf(stderr, "%s: pipelines edit requires --file and at least one --op\n", prog)
		return exitUsage
	}
	ops := make([]json.RawMessage, 0, len(raw))
	for _, op := range raw {
		if !json.Valid([]byte(op)) {
			_, _ = fmt.Fprintf(stderr, "%s: --op is not valid JSON: %s\n", prog, op)
			return exitUsage
		}
		ops = append(ops, json.RawMessage(op))
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read %s: %w", *file, err))
	}
	res, err := client.EditPipeline(context.Background(), string(data), ops)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("edit %s: %w", *file, err))
	}
	return c.write(of, res, func() {
		_, _ = fmt.Fprint(stdout, res.YAML)
	})
}
