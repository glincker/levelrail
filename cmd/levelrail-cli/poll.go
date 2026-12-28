package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	// envPollErrorGrace bounds how long a wait rides out failed reads in a row.
	envPollErrorGrace     = "APP_CLI_POLL_ERROR_GRACE"
	pollErrorGraceDefault = 2 * time.Minute
)

// isTransportError reports whether the request never got a full answer.
func isTransportError(err error) bool {
	// ref: ccbc749601fe
	var netErr net.Error
	return errors.As(err, &netErr) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// isTransientPollError adds the answers a restarting server or proxy gives.
func isTransientPollError(err error) bool {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.StatusCode {
		case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	return isTransportError(err)
}

// waitEndedError marks a wait that stopped watching work which may still be running.
type waitEndedError struct {
	msg   string
	cause error
}

func (e *waitEndedError) Error() string { return e.msg }

func (e *waitEndedError) Unwrap() error { return e.cause }

// pollGuard tracks one wait's run of failed reads.
type pollGuard struct {
	grace time.Duration
	since time.Time
}

func newPollGuard() *pollGuard {
	return &pollGuard{grace: envDurationOr(os.LookupEnv, envPollErrorGrace, pollErrorGraceDefault)}
}

// failed returns nil when the wait should read again, else the error to stop with.
func (g *pollGuard) failed(err error) error {
	if !isTransientPollError(err) {
		return err
	}
	if g.since.IsZero() {
		g.since = time.Now()
	}
	if time.Since(g.since) <= g.grace {
		return nil
	}
	return &waitEndedError{msg: fmt.Sprintf("lost contact for %s, the work may still be running on the server: %v", g.grace, err), cause: err}
}

func (g *pollGuard) ok() { g.since = time.Time{} }

// withResume adds the command that picks a stopped wait back up.
func withResume(err error, command string) error {
	var ended *waitEndedError
	if !errors.As(err, &ended) {
		return err
	}
	return fmt.Errorf("%w\ncheck it with: %s", err, command)
}

// pollUntil re-reads a resource until done reports true or timeout passes,
// riding out transient read errors.
func pollUntil[T any](ctx context.Context, timeout, interval time.Duration, cur T, get func(context.Context) (T, error), done func(T) bool) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	guard := newPollGuard()
	stillRunning := func() error {
		return &waitEndedError{msg: fmt.Sprintf("still running after %s", timeout), cause: ctx.Err()}
	}
	for !done(cur) {
		select {
		case <-ctx.Done():
			return cur, stillRunning()
		case <-time.After(interval):
		}
		next, err := get(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return cur, stillRunning()
			}
			if err = guard.failed(err); err != nil {
				return cur, err
			}
			continue
		}
		guard.ok()
		cur = next
	}
	return cur, nil
}
