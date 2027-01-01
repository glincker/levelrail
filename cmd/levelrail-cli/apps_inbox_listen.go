package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	inboxListenInterval    = 2 * time.Second
	inboxListenMinInterval = 500 * time.Millisecond
	inboxForwardTimeout    = 30 * time.Second
)

// inboxForwardSkip are request headers that describe the original connection, not the webhook.
var inboxForwardSkip = []string{"Accept-Encoding", "Connection", "Content-Length", "Host", "Keep-Alive", "Proxy-Authorization",
	"Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

// inboxForwardEvent is all that listen prints about a delivery: never its body or headers.
type inboxForwardEvent struct {
	ID         string `json:"id"`
	Size       int64  `json:"size"`
	HTTPStatus int    `json:"http_status,omitempty"`
	Error      string `json:"error,omitempty"`
}

type inboxListener struct {
	client         *apiclient.Client
	app, hookID    string
	target         *url.URL
	hc             *http.Client
	seen           map[string]bool
	jsonOut        bool
	stdout, stderr io.Writer
}

func isForwardHost(host string) bool {
	// ref: d5611fa9baae
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// parseForwardURL accepts only a plain http or https URL on this machine.
func parseForwardURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || !isForwardHost(u.Hostname()) {
		return nil, errors.New("--forward must be an http or https URL on localhost, 127.0.0.1 or [::1], without credentials")
	}
	return u, nil
}

// localForwardClient never uses a proxy or follows redirects, and checks the address it dials,
// so a resolver that maps localhost elsewhere cannot send a webhook off this machine.
func localForwardClient() *http.Client {
	d := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil || !isForwardHost(host) {
			return errors.New("refused a non-loopback address")
		}
		return nil
	}}
	return &http.Client{
		Timeout:       inboxForwardTimeout,
		Transport:     &http.Transport{DialContext: d.DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (l *inboxListener) emit(ev inboxForwardEvent) {
	if l.jsonOut {
		_ = json.NewEncoder(l.stdout).Encode(ev)
		return
	}
	if ev.Error != "" {
		_, _ = fmt.Fprintf(l.stdout, "%s  %d bytes  %s\n", ev.ID, ev.Size, ev.Error)
		return
	}
	_, _ = fmt.Fprintf(l.stdout, "%s  %d bytes  HTTP %d\n", ev.ID, ev.Size, ev.HTTPStatus)
}

// forward POSTs one delivery. Transport errors are not echoed, since they can quote the URL's query.
func (l *inboxListener) forward(ctx context.Context, d apiclient.WebhookInboxDelivery) {
	ev := inboxForwardEvent{ID: d.ID, Size: d.Size}
	if d.Binary {
		ev.Error = "skipped: a binary body cannot be read through the API"
		l.emit(ev)
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.target.String(), bytes.NewBufferString(d.Body))
	if err != nil {
		ev.Error = "could not build the request"
		l.emit(ev)
		return
	}
	for name, values := range d.Headers {
		if !slices.Contains(inboxForwardSkip, http.CanonicalHeaderKey(name)) {
			for _, v := range values {
				req.Header.Add(name, v)
			}
		}
	}
	resp, err := l.hc.Do(req)
	if err != nil {
		ev.Error = "could not reach the local URL"
		l.emit(ev)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	ev.HTTPStatus = resp.StatusCode
	l.emit(ev)
}

func inboxDenied(err error) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden)
}

// poll forwards the unseen deliveries oldest first. Only a permission error is returned;
// anything else is reported and retried on the next poll.
func (l *inboxListener) poll(ctx context.Context) error {
	rows, err := l.client.ListWebhookInboxDeliveries(ctx, l.app, l.hookID)
	if err != nil {
		if inboxDenied(err) {
			return err
		}
		if ctx.Err() == nil {
			_, _ = fmt.Fprintf(l.stderr, "warning: could not list deliveries, retrying: %v\n", err)
		}
		return nil
	}
	slices.SortStableFunc(rows, func(a, b apiclient.WebhookInboxDelivery) int { return strings.Compare(a.ReceivedAt, b.ReceivedAt) })
	for _, row := range rows {
		if l.seen[row.ID] || ctx.Err() != nil {
			continue
		}
		d, err := l.client.GetWebhookInboxDelivery(ctx, l.app, l.hookID, row.ID)
		if err != nil {
			if inboxDenied(err) {
				return err
			}
			if ctx.Err() == nil {
				_, _ = fmt.Fprintf(l.stderr, "warning: could not read delivery %s, retrying: %v\n", row.ID, err)
			}
			continue
		}
		l.seen[row.ID] = true
		l.forward(ctx, d)
	}
	return nil
}

// run marks what is already stored as seen, then forwards new deliveries until ctx ends.
func (l *inboxListener) run(ctx context.Context, interval time.Duration) error {
	rows, err := l.client.ListWebhookInboxDeliveries(ctx, l.app, l.hookID)
	if err != nil {
		return err
	}
	l.seen = make(map[string]bool, len(rows))
	for _, r := range rows {
		l.seen[r.ID] = true
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			if err := l.poll(ctx); err != nil {
				return err
			}
		}
	}
}

// runAppsInboxListen implements "apps inbox listen".
func runAppsInboxListen(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps inbox listen"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print one JSON line per delivery", stderr)
	var forward string
	var interval time.Duration
	fs.StringVar(&forward, "forward", "", "localhost URL that new webhooks are POSTed to")
	fs.DurationVar(&interval, "interval", inboxListenInterval, "poll interval")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsInboxUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, label, "2 arguments", 2)
	if !ok {
		return exitUsage
	}
	target, err := parseForwardURL(forward)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s", err.Error()))
	}
	if interval < inboxListenMinInterval {
		return reportError(stdout, stderr, jsonOut, newValidationError("--interval must be at least %s", inboxListenMinInterval))
	}
	l := &inboxListener{client: apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), app: pos[0], hookID: pos[1],
		target: target, hc: localForwardClient(), jsonOut: jsonOut, stdout: stdout, stderr: stderr}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, _ = fmt.Fprintf(stderr, "listening for new webhooks on hook %s, press Ctrl-C to stop\n", l.hookID)
	if err := l.run(ctx, interval); err != nil && ctx.Err() == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, l.app, err))
	}
	return exitOK
}
