package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

const (
	envUpWatchPoll     = "APP_UP_WATCH_POLL"     //nolint:gosec // a variable name, not a credential
	envUpWatchDebounce = "APP_UP_WATCH_DEBOUNCE" //nolint:gosec // a variable name, not a credential
	defaultUpWatchPoll = "500ms"
	defaultUpWatchWait = "1s"
)

// upWatchFlags are the flags only "up --watch" reads.
type upWatchFlags struct {
	on       bool
	live     bool
	poll     string
	debounce string
}

// upWatchRun is everything "up --watch" takes over from "up".
type upWatchRun struct {
	flags     upFlags
	watch     upWatchFlags
	dir       string
	yes       bool
	timeout   string
	token     string
	apiURL    string
	profile   string
	jsonOut   bool
	of        outputFlags
	lookupEnv func(string) (string, bool)
}

func upWatchDuration(flagName, value, env, def string, lookupEnv func(string) (string, bool)) (time.Duration, error) {
	// ref: bcaab79b833c
	if value == "" {
		if v, ok := lookupEnv(env); ok && v != "" {
			value = v
		} else {
			value = def
		}
	}
	d, err := parseDurationOrZero(value)
	if err != nil || d <= 0 {
		return 0, newValidationError("%s (or %s) must be a positive duration, got %q", flagName, env, value)
	}
	return d, nil
}

// deployArgs is the "deploy" command line for one round. A preview keeps the app's own settings,
// so port and variables are only sent to the app itself.
func (r upWatchRun) deployArgs(preview string, yes bool) []string {
	f := r.flags
	if preview != "" {
		f.port, f.env = 0, nil
	}
	args := upAsDeployArgs(f, r.dir, false, yes, r.timeout, r.token, r.apiURL, r.profile, r.jsonOut, r.of)
	if preview == "" {
		return args
	}
	last := len(args) - 1
	return append(args[:last:last], "--preview="+preview, args[last])
}

// runUpWatch deploys dir, then deploys it again after each change until interrupted.
func runUpWatch(prog string, r upWatchRun, stdout, stderr io.Writer, stdin io.Reader) int {
	fail := func(err error) int { return reportError(stdout, stderr, r.jsonOut, err) }
	poll, err := upWatchDuration("--poll", r.watch.poll, envUpWatchPoll, defaultUpWatchPoll, r.lookupEnv)
	if err != nil {
		return fail(err)
	}
	debounce, err := upWatchDuration("--debounce", r.watch.debounce, envUpWatchDebounce, defaultUpWatchWait, r.lookupEnv)
	if err != nil {
		return fail(err)
	}
	maxBytes, err := uploadMaxBytes(r.lookupEnv)
	if err != nil {
		return fail(err)
	}
	ctx := context.Background()
	name := r.flags.name
	if name == "" {
		name = dirAppName(r.dir)
	}
	preview := ""
	exists := false
	if !r.watch.live {
		client := apiClientFromFlags(prog, r.apiURL, r.token, r.profile, r.lookupEnv)
		if exists, err = previewAppExists(ctx, client, name); err != nil {
			return fail(fmt.Errorf("look up app %q: %w", name, err))
		}
		preview = defaultPreviewName(r.dir, r.lookupEnv)
		if exists && (r.flags.port != 0 || (r.flags.env != nil && len(r.flags.env.asArgs()) > 0)) {
			return fail(newValidationError("app %q exists, so --watch deploys a preview with the app's own settings: add --live to apply --port, --env, --env-file or --secret", name))
		}
	}

	say := func(format string, a ...any) {
		_, _ = fmt.Fprintf(stderr, format+"\n", a...)
	}
	w := treeWatcher{
		fingerprint: func(ctx context.Context) (string, error) { return treeFingerprint(ctx, r.dir, maxBytes) },
		sleep:       sleepCtx,
		poll:        poll,
		debounce:    debounce,
		warn:        stderr,
	}
	deployed, err := w.fingerprint(ctx)
	if err != nil {
		return fail(err)
	}
	// A preview copies a running app, so the first round of a new app goes to the app itself.
	target := preview
	if !exists {
		target = ""
	}
	yes := r.yes
	first := true
	for {
		if target != "" {
			say("watch: deploying preview %q of %q", target, name)
		} else {
			say("watch: deploying %q", name)
		}
		code := runDeployUpload(prog, r.deployArgs(target, yes), stdout, stderr, r.lookupEnv, stdin)
		if first && code != exitOK && code != exitDeployNotHealthy && code != exitDeployTimeout {
			return code
		}
		first, yes, target = false, true, preview
		say("watch: waiting for changes in %s (ctrl-c stops)", r.dir)

		waitCtx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		next, err := w.next(waitCtx, deployed)
		interrupted := waitCtx.Err() != nil
		stop()
		if interrupted {
			return exitOK
		}
		if err != nil {
			return fail(err)
		}
		deployed = next
	}
}
