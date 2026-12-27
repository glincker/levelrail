package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsBrokerUsage(prog string) string {
	// ref: ba405bd749e8
	return fmt.Sprintf(`Usage:
  %[1]s apps broker list <name> [flags]                    show an app's credential broker routes
  %[1]s apps broker set <name> --route R --upstream URL --header H --secret S [flags]
  %[1]s apps broker remove <name> --route R [flags]        remove one route

A route lets the app call one https upstream without ever holding the key.
A small proxy next to the app adds the header from a stored secret, only on
requests to that upstream. The app gets a placeholder key and a base URL.
`, prog)
}

func runAppsBroker(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsBrokerUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsBrokerUsage(prog))
		return exitOK
	case "list":
		return runAppsBrokerList(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runAppsBrokerSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "remove":
		return runAppsBrokerRemove(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown apps broker subcommand %q\n\n", prog, args[0])
	_, _ = fmt.Fprint(stderr, appsBrokerUsage(prog))
	return exitUsage
}

func runAppsBrokerList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps broker list", "print the routes as JSON to stdout and nothing else", stderr)
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps broker list", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.ListAppBrokers(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list credential brokers for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if len(res.Routes) == 0 {
			_, _ = fmt.Fprintln(stdout, "no credential broker routes")
		}
		for _, r := range res.Routes {
			_, _ = fmt.Fprintf(stdout, "%s  %s  header %s  secret %s\n", r.Name, r.Upstream, r.Header, r.SecretName)
		}
	})
}

func runAppsBrokerSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps broker set", "print the saved route as JSON to stdout and nothing else", stderr)
	var req apiclient.AppBrokerRoute
	fs.StringVar(&req.Name, "route", "", "route name (lowercase letters, digits, dashes)")
	fs.StringVar(&req.Upstream, "upstream", "", "https base URL the proxy may reach")
	fs.StringVar(&req.Header, "header", "Authorization", "header the proxy sets")
	fs.StringVar(&req.ValuePrefix, "prefix", "", "text put before the secret in the header, such as \"Bearer \"")
	fs.StringVar(&req.SecretName, "secret", "", "name of the app secret that holds the key")
	fs.StringVar(&req.BaseURLEnv, "base-url-env", "", "env var that receives the proxy base URL")
	fs.StringVar(&req.KeyEnv, "key-env", "", "env var that receives a placeholder key")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps broker set", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	// The PUT replaces the route, so keep the stored fields not passed.
	var readErr error
	if req.Name != "" && anyUnset(fs, "upstream", "header", "prefix", "secret", "base-url-env", "key-env") {
		list, gerr := client.ListAppBrokers(context.Background(), name)
		readErr = gerr
		for _, cur := range list.Routes {
			if cur.Name != req.Name {
				continue
			}
			var oerr error
			req, oerr = overlaySupplied(fs, cur, req, map[string]string{"route": "name", "prefix": "value_prefix", "secret": "stored_key"})
			if oerr != nil {
				return reportError(stdout, stderr, jsonOut, oerr)
			}
		}
	}
	if req.Name == "" || req.Upstream == "" || req.SecretName == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps broker set requires --route, --upstream and --secret\n", prog)
		return exitUsage
	}
	if readErr != nil && !isAPINotFound(readErr) {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read credential brokers of %q: %w", name, readErr))
	}
	res, err := client.SetAppBroker(context.Background(), name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set credential broker for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "route %q saved for app %q\n", res.Name, name)
	})
}

func runAppsBrokerRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps broker remove", "print {\"removed\": true} as JSON to stdout and nothing else", stderr)
	var route string
	fs.StringVar(&route, "route", "", "route name to remove")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps broker remove", "app name")
	if !ok || route == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps broker remove requires an app name and --route\n", prog)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.DeleteAppBroker(context.Background(), name, route); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove credential broker for app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]bool{"removed": true}, func() {
		_, _ = fmt.Fprintf(stdout, "route %q removed from app %q\n", route, name)
	})
}
