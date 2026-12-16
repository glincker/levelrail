package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

func runProxyConfig(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "proxy config", "print the routes and ports as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "only this app")
	node := fs.String("node", "", "only apps on this node id")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s proxy config [--app NAME] [--node ID] [flags]\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetProxyConfig(context.Background(), *app, *node)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("proxy config: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if len(res.Routes) == 0 && len(res.Ports) == 0 {
			_, _ = fmt.Fprintln(stdout, "no routes or published ports")
			return
		}
		for _, r := range res.Routes {
			_, _ = fmt.Fprintf(stdout, "%s\n\n", r.Snippet)
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tKIND\tCONTAINER\tHOST\tPROTO\tBIND")
		for _, p := range res.Ports {
			host := "auto"
			if p.HostPort > 0 {
				host = fmt.Sprint(p.HostPort)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\n", p.App, p.Kind, p.ContainerPort, host, p.Protocol, p.Bind)
		}
		_ = tw.Flush()
	})
}
