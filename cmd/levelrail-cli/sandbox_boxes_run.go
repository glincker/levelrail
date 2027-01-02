package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	sandboxBoxReadyTimeout  = 5 * time.Minute
	sandboxBoxDeleteTimeout = 2 * time.Minute
)

// sandboxBoxRunCommand creates a box, runs one command in it and deletes the box again.
func sandboxBoxRunCommand(prog string, stderr io.Writer, remote *int) apiCmd {
	// ref: af2f82ecd468
	var template string
	var ttl, timeout int
	var keep bool
	return apiCmd{label: "sandbox box run", usage: sandboxHubUsage, args: 2,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&template, "template", "", "template as ID or ID@VERSION; the provider default when empty")
			fs.IntVar(&ttl, "ttl", 0, "seconds until the box is deleted, 60 to 86400; the server default when 0")
			fs.IntVar(&timeout, "timeout", 0, "seconds the command may take, 1 to 600")
			fs.BoolVar(&keep, "keep", false, "leave the box running afterwards")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			ctx, stop := notifySandboxInterrupt(ctx, stderr, keep)
			defer stop()
			account := pos[0]
			// Not cancelled by an interrupt: the id is needed to delete what was created.
			box, err := c.CreateSandboxBox(context.WithoutCancel(ctx), account, "", template, ttl)
			if err != nil {
				noteSandboxBoxMaybeCreated(stderr, prog, account, err)
				return nil, nil, err
			}
			id := sanitizeServerText(box.ID)
			defer func() {
				if keep {
					_, _ = fmt.Fprintf(stderr, "kept box %s, delete it with: %s sandbox box delete %s %s\n", id, prog, sanitizeServerText(account), id)
					return
				}
				dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sandboxBoxDeleteTimeout)
				defer cancel()
				if err := c.DeleteSandboxBox(dctx, account, box.ID, ""); err != nil {
					_, _ = fmt.Fprintf(stderr, "could not delete box %s: %s\ndelete it with: %s sandbox box delete %s %s\n", id, sanitizeServerText(err.Error()), prog, sanitizeServerText(account), id)
					if *remote == exitOK {
						*remote = exitAPIError
					}
				}
			}()
			if err := awaitSandboxBox(ctx, c, account, box); err != nil {
				return nil, nil, err
			}
			res, err := c.ExecSandboxBox(ctx, account, box.ID, pos[1], timeout, "")
			if err != nil {
				return nil, nil, err
			}
			*remote = remoteExit(res)
			return res, func(w io.Writer) { writeSandboxExec(w, res) }, nil
		}}
}

// noteSandboxBoxMaybeCreated warns when a failed create or fork may still have made a box.
func noteSandboxBoxMaybeCreated(stderr io.Writer, prog, account string, err error) {
	var apiErr *apiError
	// A server error can follow a create that happened.
	if err == nil || (errors.As(err, &apiErr) && apiErr.StatusCode < http.StatusInternalServerError) {
		return
	}
	_, _ = fmt.Fprintf(stderr, "a box may have been created, check with: %s sandbox box list %s\n", prog, sanitizeServerText(account))
}

// notifySandboxInterrupt cancels on the first signal; a second one ends the process, even mid delete.
func notifySandboxInterrupt(ctx context.Context, stderr io.Writer, keep bool) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	// Notify would undo nohup, so an ignored hangup stays ignored.
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	got := make(chan os.Signal, 1)
	signal.Notify(got, signals...)
	go func() {
		select {
		case <-got:
			signal.Stop(got)
			msg := "interrupted, will delete the box"
			if keep {
				msg = "interrupted, the box is kept"
			}
			_, _ = fmt.Fprintln(stderr, msg)
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, func() { signal.Stop(got); cancel() }
}

// awaitSandboxBox polls until the box can run commands.
func awaitSandboxBox(ctx context.Context, c *Client, account string, box apiclient.SandboxBox) error {
	if box.State == "running" {
		return nil
	}
	final, code, err := waitForOperation(ctx, sandboxBoxReadyTimeout, sandboxPollInterval, box,
		func(b apiclient.SandboxBox) string {
			switch b.State {
			case "running":
				return "succeeded"
			case "deleted", "deleting", "failed", "error":
				return "failed"
			}
			return b.State
		},
		func(ctx context.Context) (apiclient.SandboxBox, bool, error) {
			list, err := c.ListSandboxBoxes(ctx, account)
			for _, b := range list.Boxes {
				if b.ID == box.ID {
					return b, true, err
				}
			}
			return apiclient.SandboxBox{}, false, err
		})
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("interrupted while waiting for the box: %w", ctx.Err())
	case err != nil:
		return fmt.Errorf("wait for the box: %w", err)
	case code != exitOK:
		return fmt.Errorf("the box did not start, last state %q", sanitizeServerText(final.State))
	}
	return nil
}
