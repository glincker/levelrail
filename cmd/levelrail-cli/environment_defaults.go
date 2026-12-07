package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

func environmentsDefaultsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s environments defaults show <id> [flags]
  %[1]s environments defaults set <id> [--memory-mb N] [--cpu F] [--request-memory-mb N] [--request-cpu F] [flags]
  %[1]s environments defaults clear <id> [flags]

Apps created in the environment without their own resources inherit these
limits and requests; explicit app values always win and the lowest quota
ceiling still applies. Unset flags keep their current value; 0 clears a
resource default.
`, prog)
}

// runEnvironmentsDefaults implements "environments defaults show|set|clear <id>".
func runEnvironmentsDefaults(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || (args[0] != "show" && args[0] != "set" && args[0] != "clear") {
		_, _ = fmt.Fprint(stderr, environmentsDefaultsUsage(prog))
		return exitUsage
	}
	verb := args[0]
	fs, tokenP, urlP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "environments defaults "+verb, "print the result as JSON", stderr)
	var memMB, reqMemMB int64
	var cpu, reqCPU float64
	if verb == "set" {
		fs.Int64Var(&memMB, "memory-mb", 0, "default memory limit in MB (0 clears)")
		fs.Float64Var(&cpu, "cpu", 0, "default CPU limit in cores (0 clears)")
		fs.Int64Var(&reqMemMB, "request-memory-mb", 0, "default memory request in MB (0 clears)")
		fs.Float64Var(&reqCPU, "request-cpu", 0, "default CPU request in cores (0 clears)")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsDefaultsUsage(prog)) }
	token, apiURL, profile, jsonOut, of, code, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenP, urlP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: environments defaults %s requires an environment id\n\n", prog, verb)
		fs.Usage()
		return exitUsage
	}
	id := fs.Arg(0)
	client := apiClientFromFlags(prog, apiURL, token, profile, lookupEnv)
	ctx := context.Background()
	var res apiclient.EnvironmentDefaultsResource
	var err error
	switch verb {
	case "show":
		res, err = client.GetEnvironmentDefaults(ctx, id)
	case "clear":
		res, err = client.ClearEnvironmentDefaults(ctx, id)
	case "set":
		var req apiclient.SetEnvironmentDefaultsRequest
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "memory-mb":
				req.MemoryMB = &memMB
			case "cpu":
				req.CPU = &cpu
			case "request-memory-mb":
				req.RequestMemoryMB = &reqMemMB
			case "request-cpu":
				req.RequestCPU = &reqCPU
			}
		})
		res, err = client.SetEnvironmentDefaults(ctx, id, req)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("defaults of environment %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printEnvironmentDefaults(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printEnvironmentDefaults(out io.Writer, d apiclient.EnvironmentDefaultsResource) {
	none := func(s string, zero bool) string {
		if zero {
			return "none"
		}
		return s
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	_, _ = fmt.Fprintf(out, "environment %s (%s)\n", d.Name, d.EnvironmentID)
	_, _ = fmt.Fprintf(out, "memory limit (MB):   %s\n", none(strconv.FormatInt(d.MemoryMB, 10), d.MemoryMB == 0))
	_, _ = fmt.Fprintf(out, "cpu limit (cores):   %s\n", none(f(d.CPU), d.CPU == 0))
	_, _ = fmt.Fprintf(out, "memory request (MB): %s\n", none(strconv.FormatInt(d.RequestMemoryMB, 10), d.RequestMemoryMB == 0))
	_, _ = fmt.Fprintf(out, "cpu request (cores): %s\n", none(f(d.RequestCPU), d.RequestCPU == 0))
}
