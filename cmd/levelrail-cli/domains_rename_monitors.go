package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	renameMonitorPlanned = "planned"
	renameMonitorMoved   = "moved"
	renameMonitorFailed  = "failed"
)

// renameMonitor is one uptime monitor that checks the old name.
type renameMonitor struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	From    string `json:"from"`
	To      string `json:"to"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
	Command string `json:"command,omitempty"`
}

// repointMonitor returns the change that moves m from one host to another.
// A monitor that only accepts redirects watches the redirect itself and stays.
func repointMonitor(m apiclient.Monitor, from, to string) (patch apiclient.MonitorPatch, was, now string, ok bool) {
	// ref: 59155fd2bc9c
	same := func(h string) bool { return strings.EqualFold(strings.TrimSuffix(h, "."), from) }
	if m.Kind != "http" {
		if !same(m.Host) {
			return patch, "", "", false
		}
		patch.Host, was, now = &to, m.Host, to
	} else {
		u, err := url.Parse(m.URL)
		if err != nil || !same(u.Hostname()) || onlyRedirects(m.Expect) {
			return patch, "", "", false
		}
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort(to, port)
		} else {
			u.Host = to
		}
		next := u.String()
		patch.URL, was, now = &next, m.URL, next
	}
	if same(m.Name) {
		patch.Name = &to
	}
	return patch, was, now, true
}

func onlyRedirects(expect []apiclient.MonitorRange) bool {
	return len(expect) > 0 && !slices.ContainsFunc(expect, func(r apiclient.MonitorRange) bool {
		return r.Min < http.StatusMultipleChoices || r.Max >= http.StatusBadRequest
	})
}

// repointCommand does by hand what the failed update did not. Header values are never readable.
func repointCommand(prog string, m apiclient.Monitor, now string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	flag := "--url"
	if m.Kind != "http" {
		flag = "--host"
	}
	cmd := fmt.Sprintf("%s monitors update %s %s %s", prog, m.ID, flag, quote(now))
	for _, h := range m.HeaderNames {
		cmd += " --header " + quote(h+"=VALUE")
	}
	return sanitizeServerText(cmd)
}

// planRenameMonitors only reads. A failed read never blocks the rename, it is returned as a note.
func planRenameMonitors(ctx context.Context, c *Client, o renameOpts) ([]renameMonitor, string) {
	monitors, err := c.ListMonitors(ctx)
	if err != nil {
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil, ""
		}
		return nil, sanitizeServerText(fmt.Sprintf("monitors could not be read, so none will be repointed (check %s monitors list): %v", o.prog, err))
	}
	var out []renameMonitor
	for _, m := range monitors {
		if _, was, now, ok := repointMonitor(m, o.from, o.to); ok {
			out = append(out, renameMonitor{ID: sanitizeServerText(m.ID), Name: sanitizeServerText(m.Name), From: sanitizeServerText(was), To: sanitizeServerText(now), Status: renameMonitorPlanned})
		}
	}
	return out, ""
}

// moveRenameMonitors runs after the rename worked, so a failure is reported and nothing is rolled back.
// It reports whether every planned monitor was moved or no longer needs it.
func moveRenameMonitors(ctx context.Context, c *Client, o renameOpts, planned []renameMonitor) ([]renameMonitor, bool) {
	current, listErr := c.ListMonitors(ctx)
	ok := true
	var out []renameMonitor
	for _, p := range planned {
		fail := func(err error, command string) {
			p.Status, p.Error, p.Command, ok = renameMonitorFailed, sanitizeServerText(err.Error()), command, false
			out = append(out, p)
		}
		if listErr != nil {
			fail(listErr, sanitizeServerText(fmt.Sprintf("%s monitors list, then %s monitors update %s", o.prog, o.prog, p.ID)))
			continue
		}
		i := slices.IndexFunc(current, func(m apiclient.Monitor) bool { return m.ID == p.ID })
		if i < 0 {
			continue
		}
		patch, _, now, needed := repointMonitor(current[i], o.from, o.to)
		if !needed {
			continue
		}
		if _, err := c.UpdateMonitor(ctx, p.ID, patch); err != nil {
			fail(err, repointCommand(o.prog, current[i], now))
			continue
		}
		p.Status = renameMonitorMoved
		out = append(out, p)
	}
	return out, ok
}

func printRenameMonitors(out io.Writer, monitors []renameMonitor) {
	for _, m := range monitors {
		switch m.Status {
		case renameMonitorPlanned:
			_, _ = fmt.Fprintf(out, "  repoint monitor %s: %s to %s\n", m.Name, m.From, m.To)
		case renameMonitorMoved:
			_, _ = fmt.Fprintf(out, "monitor %s now checks %s\n", m.Name, m.To)
		default:
			_, _ = fmt.Fprintf(out, "monitor %s still checks %s: %s. Fix with: %s\n", m.Name, m.From, m.Error, m.Command)
		}
	}
}
