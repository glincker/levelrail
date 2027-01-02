package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// runAppsBuildHooks dispatches "apps build-hooks list|create|allow|rotate|revoke|requests|run-again": the CLI for /api/v1/apps/{name}/build-hooks.
func runAppsBuildHooks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsBuildHooksUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsBuildHooksUsage(prog))
		return exitOK
	case "list", "create", "allow", "rotate", "revoke", "requests", "run-again":
		return runAppsBuildHooksVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps build-hooks subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsBuildHooksUsage(prog))
		return exitUsage
	}
}

func appsBuildHooksUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps build-hooks list <app-name> [flags]                  list the app's hooks and when each last fired
  %[1]s apps build-hooks create <app-name> --name NAME [--branch B] [--allow-cidrs LIST] [flags]   mint a hook URL (shown once)
  %[1]s apps build-hooks allow <app-name> <hook-id> --allow-cidrs LIST|--allow-any [flags]   set which source addresses may call the hook
  %[1]s apps build-hooks rotate <app-name> <hook-id> [flags]      replace a hook's secret, the old URL stops working
  %[1]s apps build-hooks revoke <app-name> <hook-id> [flags]      delete a hook
  %[1]s apps build-hooks requests <app-name> <hook-id> [flags]    list the hook's recent calls and why any were refused
  %[1]s apps build-hooks run-again <app-name> <hook-id> <request-id> [flags]   run an accepted call again

POST to the hook URL (no auth header) to build and deploy the app's git source.
An optional JSON body {"title": "...", "body": "..."} reaches the build as the
TRIGGER_TITLE and TRIGGER_BODY build args (declare them with ARG).
With an allowlist (comma-separated CIDRs or addresses), a call from any other
source answers 403 and builds nothing.
`, prog)
}

func runAppsBuildHooksVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps build-hooks " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	hookName := fs.String("name", "", "hook name (create)")
	branch := fs.String("branch", "", "branch to build, default the app's git branch (create)")
	allowCIDRs := fs.String("allow-cidrs", "", "comma-separated CIDRs or addresses that may call the hook (create, allow)")
	allowAny := fs.Bool("allow-any", false, "clear the allowlist so any source may call the hook (allow)")
	wantArgs, argsLabel, usageArgs := 1, "an app name", "<app-name>"
	switch verb {
	case "rotate", "revoke", "allow", "requests":
		wantArgs, argsLabel, usageArgs = 2, "an app name and a hook id", "<app-name> <hook-id>"
	case "run-again":
		wantArgs, argsLabel, usageArgs = 3, "an app name, a hook id and a request id", "<app-name> <hook-id> <request-id>"
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s %s [flags]\n\n", prog, label, usageArgs)
		_, _ = fmt.Fprint(stderr, appsBuildHooksUsage(prog))
		_, _ = fmt.Fprint(stderr, "\nFlags:\n")
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, label, argsLabel, wantArgs)
	if !ok {
		return exitUsage
	}
	if verb == "create" && strings.TrimSpace(*hookName) == "" {
		return usageError(stderr, prog, fmt.Sprintf("%s requires --name", label))
	}
	cidrs := splitCIDRFlag(*allowCIDRs)
	if verb == "allow" && (len(cidrs) == 0) == !*allowAny {
		return usageError(stderr, prog, fmt.Sprintf("%s requires exactly one of --allow-cidrs or --allow-any", label))
	}
	appName := rest[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var (
		result any
		plain  func()
		err    error
	)
	switch verb {
	case "list":
		var hooks []buildHookResource
		hooks, err = client.ListBuildHooks(ctx, appName)
		result, plain = hooks, func() { printBuildHooks(stdout, prog, appName, hooks) }
	case "create", "rotate":
		var h buildHookResource
		if verb == "create" {
			h, err = client.CreateBuildHook(ctx, appName, strings.TrimSpace(*hookName), strings.TrimSpace(*branch), cidrs)
		} else {
			h, err = client.RotateBuildHook(ctx, appName, rest[1])
		}
		result, plain = h, func() {
			_, _ = fmt.Fprintf(stdout, "hook %s (%s)\nURL (shown once):\n  POST %s%s\n", h.Name, h.ID, client.PublicURL(ctx), h.Path)
		}
	case "requests":
		var reqs []buildHookRequestResource
		reqs, err = client.ListBuildHookRequests(ctx, appName, rest[1])
		result, plain = reqs, func() { printBuildHookRequests(stdout, reqs) }
	case "run-again":
		var req buildHookRequestResource
		req, err = client.RunBuildHookRequest(ctx, appName, rest[1], rest[2])
		result, plain = req, func() { _, _ = fmt.Fprintf(stdout, "running again as %s\n", req.ID) }
	case "allow":
		var h buildHookResource
		h, err = client.SetBuildHookAllowedCIDRs(ctx, appName, rest[1], cidrs)
		result, plain = h, func() {
			_, _ = fmt.Fprintf(stdout, "hook %s (%s) allows %s\n", h.Name, h.ID, buildHookAllowLabel(h.AllowedCIDRs))
		}
	default:
		if err = client.RevokeBuildHook(ctx, appName, rest[1]); err == nil {
			result, plain = map[string]string{"revoked": rest[1]}, func() { _, _ = fmt.Fprintf(stdout, "revoked %s\n", rest[1]) }
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("build-hooks %s for app %q: %w", verb, appName, err))
	}
	return writeResult(stdout, stderr, of, result, plain)
}

func printBuildHooks(out io.Writer, prog, app string, hooks []buildHookResource) {
	if len(hooks) == 0 {
		_, _ = fmt.Fprintf(out, "no build hooks\ncreate one: %s apps build-hooks create %s --name NAME\n", prog, app)
		return
	}
	for _, h := range hooks {
		last, branch := "never", "default"
		if h.LastTriggeredAt != nil {
			last = h.LastTriggeredAt.Format(time.RFC3339)
		}
		if h.Branch != "" {
			branch = h.Branch
		}
		used := "never"
		if h.LastUsedAt != nil {
			used = h.LastUsedAt.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(out, "%s  %s  branch=%s  allow=%s  runs=%d  last=%s  used=%s  %s\n", h.ID, h.Name, branch, buildHookAllowLabel(h.AllowedCIDRs), h.TriggerCount, last, used, h.LastResult)
		if h.LastRefusal != "" {
			_, _ = fmt.Fprintf(out, "    last refusal: %s\n", h.LastRefusal)
		}
	}
}

func printBuildHookRequests(out io.Writer, reqs []buildHookRequestResource) {
	if len(reqs) == 0 {
		_, _ = fmt.Fprintln(out, "no requests recorded")
		return
	}
	for _, r := range reqs {
		detail := r.Result
		if r.Reason != "" {
			detail = r.Reason
		}
		_, _ = fmt.Fprintf(out, "%s  %s  %s  ref=%s  sha=%s  %s\n", r.ID, r.ReceivedAt.Format(time.RFC3339), r.Outcome, r.Ref, r.SHA, detail)
	}
}

func buildHookAllowLabel(cidrs []string) string {
	if len(cidrs) == 0 {
		return "any"
	}
	return strings.Join(cidrs, ",")
}

func splitCIDRFlag(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
