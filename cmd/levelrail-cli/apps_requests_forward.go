package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/secretmask"
)

const forwardPollInterval = 2 * time.Second

func runAppsRequestForward(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2a97a9e3c1fd
	label := "apps requests forward"
	var to string
	var duration time.Duration
	usage := fmt.Sprintf(`Usage:
  %[1]s apps requests forward <app> --to localhost:PORT [--for 15m] [flags]

Sends every new request the app receives on to a server on this machine, until
Ctrl+C or the capture ends. A capture started here is stopped on exit; one that
was already running is left alone.

Masked values are never recovered: masked headers are left out and masked query
and body values arrive as %[3]s, so signature checks fail locally. Requests
whose body was not stored whole are skipped. The app still answers the sender.
%[2]s`, prog, commonFlagsHelp, secretmask.TextRedacted)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&to, "to", "", "local address to send requests to, for example localhost:3000")
		fs.DurationVar(&duration, "for", 0, "how long to capture")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 || to == "" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	addr, err := loopbackAddr(to)
	if err != nil {
		return c.invalid("--to: %v", err)
	}
	app := c.fs.Arg(0)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	current, err := c.client.GetRequestCapture(ctx, app)
	if err != nil {
		return c.fail(fmt.Errorf("read the capture of app %q: %w", app, err))
	}
	if !current.Capture.Active {
		if current, err = c.client.StartRequestCapture(ctx, app, duration); err != nil {
			return c.fail(fmt.Errorf("start a capture for app %q: %w", app, err))
		}
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if _, err := c.client.StopRequestCapture(stopCtx, app); err != nil {
				_, _ = fmt.Fprintf(stderr, "could not stop the capture, it ends on its own: %s\n", safeTerminalText(err.Error()))
			}
		}()
	}
	seen := map[string]bool{}
	for _, r := range current.Requests {
		seen[r.ID] = true
	}
	_, _ = fmt.Fprintf(stderr, "forwarding new requests of %s to %s until %s, Ctrl+C to stop\n", safeTerminalText(app), addr, current.Capture.ExpiresAt.Format(time.RFC3339))
	err = forwardLoop(ctx, c.client, app, addr, seen, newLoopbackClient(), stdout)
	if err != nil && ctx.Err() == nil {
		return c.fail(fmt.Errorf("forward requests of app %q: %w", app, err))
	}
	return exitOK
}

func forwardLoop(ctx context.Context, client *apiclient.Client, app, addr string, seen map[string]bool, local *http.Client, stdout io.Writer) error {
	tick := time.NewTicker(forwardPollInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		res, err := client.GetRequestCapture(ctx, app)
		if err != nil {
			return err
		}
		// The list is newest first.
		for _, r := range slices.Backward(res.Requests) {
			if seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			line := safeTerminalText(r.Method + " " + r.Path)
			switch {
			case r.Upgrade:
				_, _ = fmt.Fprintf(stdout, "%s  skipped: connection upgrade\n", line)
				continue
			case r.Truncated:
				_, _ = fmt.Fprintf(stdout, "%s  skipped: body larger than what is stored\n", line)
				continue
			}
			full, err := client.GetCapturedRequest(ctx, app, r.ID)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(stdout, "%s  %s\n", line, sendLocal(ctx, local, addr, full))
		}
		if !res.Capture.Active {
			_, _ = fmt.Fprintln(stdout, "the capture ended")
			return nil
		}
	}
}

// sendLocal returns what happened, in words safe to print.
func sendLocal(ctx context.Context, local *http.Client, addr string, r apiclient.CapturedRequest) string {
	if r.BodyNote != "" && r.Body == "" && r.BodyBytes > 0 {
		return "skipped: " + safeTerminalText(r.BodyNote)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, "http://"+addr, strings.NewReader(r.Body))
	if err != nil {
		return "skipped: " + safeTerminalText(err.Error())
	}
	req.URL.Path, req.URL.RawQuery = r.Path, r.Query
	var left []string
	for name, values := range r.Headers {
		switch http.CanonicalHeaderKey(name) {
		case "Host", "Content-Length", "Connection", "Keep-Alive", "Transfer-Encoding", "Upgrade", "Te", "Trailer", "Accept-Encoding", "Proxy-Authorization", "Expect":
			continue
		}
		if slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, secretmask.TextRedacted) }) {
			left = append(left, name)
			continue
		}
		for _, v := range values {
			req.Header.Add(name, v)
		}
	}
	req.Header.Set("X-Forwarded-Host", r.Host)
	res, err := local.Do(req)
	if err != nil {
		return "failed: " + safeTerminalText(err.Error())
	}
	defer func() { _ = res.Body.Close() }()
	out := fmt.Sprintf("-> %d", res.StatusCode)
	if len(left) > 0 {
		slices.Sort(left)
		out += "  (masked, not sent: " + safeTerminalText(strings.Join(left, ", ")) + ")"
	}
	if strings.Contains(r.Body, secretmask.TextRedacted) || strings.Contains(r.Query, secretmask.TextRedacted) {
		out += "  (has masked values)"
	}
	return out
}

func loopbackAddr(to string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSuffix(strings.TrimPrefix(to, "http://"), "/"))
	if err != nil || port == "" {
		return "", errors.New("give a local host and port, for example localhost:3000")
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("only localhost, 127.0.0.1 or ::1 are allowed")
	}
	return net.JoinHostPort(host, port), nil
}

// newLoopbackClient refuses any non loopback address, ignores proxy settings
// and never follows a redirect off the machine.
func newLoopbackClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return fmt.Errorf("local address %q: %w", address, err)
		}
		if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("%s is not a local address", host)
		}
		return nil
	}}
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
