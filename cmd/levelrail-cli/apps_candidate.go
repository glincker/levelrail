package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const candidateWaitPoll = 2 * time.Second

func appsCandidateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps candidate create <app-name> [--ref BRANCH|TAG|COMMIT | --image REF] [--ttl 4h]
                                             [--service KEY] [--with-init-and-sidecars] [--wait]
                                             run a new version beside the live app, on a private address
  %[1]s apps candidate list <app-name>       show the version on trial and its address
  %[1]s apps candidate promote <app-name>    make the version on trial live
  %[1]s apps candidate discard <app-name>    stop the version on trial and remove its address

The new version runs in its own copy. Visitors keep getting the live app; only
people who may open the app can sign in to the private address. Without --ref
or --image it builds the connected branch.

The copy uses the app's own variables, so what you save in it reaches the real
database. It gets no volumes, published ports or deploy hooks. The app's init
containers and sidecars stay out too, because a migration in one of them would
change the real database; --with-init-and-sidecars runs them in the copy.

When one repository deploys several services, --service picks the one to try;
the others stay as they are. "list" shows which services you can pick.

A static site is built from its connected repository, and its copy serves the
built files only: forms and rules that forward to another app do not work in it.

promote deploys exactly the version you tried, with the same approval, freeze and
signature checks as any deploy. It is refused when the app's settings or live
version changed since the trial started. One version can be on trial per app,
and it is removed at its time limit.
`, prog)
}

func runAppsCandidate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsCandidateUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsCandidateUsage(prog))
		return exitOK
	case "create", "list", "promote", "discard":
		return runAppsCandidateVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps candidate subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsCandidateUsage(prog))
		return exitUsage
	}
}

func runAppsCandidateVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps candidate "+verb, "print the result as JSON to stdout and nothing else", stderr)
	var service, image, ref, reason string
	var ttl, timeout time.Duration
	var wait, override, withHelpers bool
	fs.StringVar(&service, "service", "", "service key of a multi-service app (uses <app>-<service>)")
	if verb == "create" {
		fs.StringVar(&ref, "ref", "", "branch, tag or commit to build (default: the connected branch)")
		fs.StringVar(&image, "image", "", "run this image instead of building")
		fs.DurationVar(&ttl, "ttl", 0, "how long the version stays up, e.g. 4h (default and maximum: the server's settings)")
		fs.BoolVar(&withHelpers, "with-init-and-sidecars", false, "also run the app's init containers and sidecars in the copy; a migration in one of them changes the real database")
		fs.BoolVar(&wait, "wait", false, "wait until the version can be opened or has failed")
		fs.DurationVar(&timeout, "timeout", 15*time.Minute, "how long --wait waits")
	}
	if verb == "create" || verb == "promote" {
		fs.BoolVar(&override, "override-freeze", false, "go ahead during a deploy freeze; needs --override-reason")
		fs.StringVar(&reason, "override-reason", "", "why the freeze is overridden")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps candidate %s <app-name> [flags]\n\nFlags:\n", prog, verb)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	name, ok := requireOneArg(fs, stderr, prog, "apps candidate "+verb, "app name")
	if !ok {
		return exitUsage
	}
	if image != "" && ref != "" {
		return fail(newValidationError("use either --image or --ref, not both"))
	}
	if ttl < 0 || (ttl > 0 && ttl < time.Second) {
		return fail(newValidationError("--ttl must be at least 1s"))
	}
	app := serviceAppName(name, service)
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	switch verb {
	case "promote":
		res, err := client.PromoteDeployCandidate(ctx, app, apiclient.PromoteCandidateRequest{Confirm: true, OverrideFreeze: override, OverrideReason: reason})
		if err != nil {
			return fail(fmt.Errorf("make the version on trial of %q live: %w", app, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			if res.PendingApproval != nil {
				_, _ = fmt.Fprintf(stdout, "waiting for approval before %s goes live\n", app)
				return
			}
			_, _ = fmt.Fprintf(stdout, "the version you tried is going live on %s\n", app)
		})
	case "discard":
		if _, err := client.DiscardDeployCandidate(ctx, app); err != nil {
			return fail(fmt.Errorf("discard the version on trial of %q: %w", app, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"app": app, "status": "discarded"}, func() {
			_, _ = fmt.Fprintf(stdout, "discarded the version on trial of %s\n", app)
		})
	}

	var st apiclient.DeployCandidateState
	var err error
	if verb == "create" {
		st, err = client.StartDeployCandidate(ctx, app, apiclient.DeployCandidateRequest{Image: image, Ref: ref, TTLSeconds: int(ttl.Seconds()), OverrideFreeze: override, OverrideReason: reason, WithInitAndSidecars: withHelpers})
		if err == nil && wait {
			st, err = waitForCandidate(ctx, client, app, st, timeout, candidateWaitPoll)
		}
	} else {
		st, err = client.GetDeployCandidate(ctx, app)
	}
	if err != nil {
		return fail(fmt.Errorf("version on trial of %q: %w", app, err))
	}
	code := writeScheduledTaskResult(stdout, stderr, of, st, func() { printCandidate(stdout, prog, app, st) })
	if verb == "create" && wait && st.Candidate != nil && st.Candidate.Status == "failed" {
		return exitDeployFailed
	}
	return code
}

// waitForCandidate polls until the version can be opened or has failed.
func waitForCandidate(ctx context.Context, client *Client, app string, st apiclient.DeployCandidateState, timeout, poll time.Duration) (apiclient.DeployCandidateState, error) {
	deadline := time.Now().Add(timeout)
	for {
		if st.Candidate == nil {
			return st, errors.New("it was discarded or made live while waiting")
		}
		if st.Candidate.Status == "ready" || st.Candidate.Status == "failed" {
			return st, nil
		}
		if time.Now().After(deadline) {
			return st, fmt.Errorf("still %s after %s", st.Candidate.Status, timeout)
		}
		time.Sleep(poll)
		var err error
		if st, err = client.GetDeployCandidate(ctx, app); err != nil {
			return st, err
		}
	}
}

// printCandidateServices lists the services of the same repository, each with the command that tries it.
func printCandidateServices(w io.Writer, prog string, services []apiclient.DeployCandidateService) {
	if len(services) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "services of this repository, each can be tried on its own:")
	for _, s := range services {
		switch {
		case s.Active:
			_, _ = fmt.Fprintf(w, "  %s: on trial, see %s apps candidate list %s\n", s.Service, prog, s.Name)
		case s.Reason != "":
			_, _ = fmt.Fprintf(w, "  %s: not available, %s\n", s.Service, s.Reason)
		case !s.FromGit:
			_, _ = fmt.Fprintf(w, "  %s: %s apps candidate create %s --image REF\n", s.Service, prog, s.Name)
		default:
			_, _ = fmt.Fprintf(w, "  %s: %s apps candidate create %s\n", s.Service, prog, s.Name)
		}
	}
}

func printCandidate(w io.Writer, prog, app string, st apiclient.DeployCandidateState) {
	c := st.Candidate
	if c == nil {
		_, _ = fmt.Fprintf(w, "no version of %s is on trial\n", app)
		if !st.Available {
			_, _ = fmt.Fprintf(w, "not available here: %s\n", st.UnavailableReason)
		}
		printCandidateServices(w, prog, st.Services)
		return
	}
	version := c.CommitSHA
	if version == "" {
		version = c.Ref
	}
	if version == "" {
		version = c.Image
	}
	_, _ = fmt.Fprintf(w, "version:  %s\nstatus:   %s\naddress:  %s (sign-in required)\nremoved:  %s\n", version, c.Status, c.URL, c.ExpiresAt.Local().Format(time.RFC3339))
	if c.Reason != "" {
		_, _ = fmt.Fprintf(w, "reason:   %s\n", c.Reason)
	}
	for _, n := range st.Notes {
		_, _ = fmt.Fprintf(w, "note:     %s\n", n)
	}
	if c.Status == "ready" {
		_, _ = fmt.Fprintf(w, "make it live: %[1]s apps candidate promote %[2]s\ndiscard it:   %[1]s apps candidate discard %[2]s\n", prog, app)
	}
}
