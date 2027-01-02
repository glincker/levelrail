package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/agentguide"
)

type agentsGuideResult struct {
	Guide string `json:"guide"`
}

func runAgentsGuide(prog string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(prog+" agents guide", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = fmt.Fprint(stderr, agentsUsage(prog)) }
	jsonOut := flags.Bool("json", false, "print the result as JSON")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	if flags.NArg() > 0 {
		_, _ = fmt.Fprint(stderr, agentsUsage(prog))
		return exitUsage
	}
	text := agentguide.Render(prog)
	if *jsonOut {
		return printJSONOrFail(stdout, stderr, agentsGuideResult{Guide: text})
	}
	_, _ = fmt.Fprint(stdout, text)
	return exitOK
}
