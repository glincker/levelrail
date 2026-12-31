package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

// portFromImage fills a missing --port on the existing-image path when the image declares exactly one.
// Otherwise it returns what to add to the missing-flag error. An unreadable report returns "".
func portFromImage(ctx context.Context, client *Client, f *createFlags, stderr io.Writer) string {
	// ref: 988a36c6a8c3
	if f.image == "" || f.repo != "" || f.file != "" || f.port > 0 {
		return ""
	}
	report, err := client.PreflightNewApp(ctx, apiclient.NewAppPreflightRequest{Image: f.image, NodeID: f.nodeID})
	if err != nil {
		return ""
	}
	for _, c := range report.Checks {
		if c.ID != "image" {
			continue
		}
		if c.Status != "pass" {
			return "the image could not be read: " + sanitizeServerText(c.Reason)
		}
		switch len(c.ImagePorts) {
		case 0:
			return "the image declares no port"
		case 1:
			f.port = c.ImagePorts[0]
			_, _ = fmt.Fprintf(stderr, "using port %d, the one declared by %s\n", f.port, f.image)
			return ""
		}
		ports := make([]string, len(c.ImagePorts))
		for i, p := range c.ImagePorts {
			ports[i] = strconv.Itoa(p)
		}
		return "the image declares " + strings.Join(ports, ", ") + ", pick one with --port"
	}
	return ""
}

// preflightBeforeCreate checks a prebuilt image app before anything exists. A report that cannot be read never blocks.
func preflightBeforeCreate(ctx context.Context, client *Client, f createFlags, plan createPlan, stderr io.Writer) error {
	body := plan.CreateBody
	if plan.Build != nil || body.Image == "" || spec.IsPendingImage(body.Image) || body.Target != nil {
		return nil
	}
	req := apiclient.NewAppPreflightRequest{Name: body.Name, NodeID: body.NodeID, Image: body.Image, Port: body.Port, HostPort: f.hostPort, Domains: body.Domains}
	// Names only, a value never leaves in a check.
	for k := range body.Env {
		req.EnvKeys = append(req.EnvKeys, k)
	}
	for k := range body.Secrets {
		req.EnvKeys = append(req.EnvKeys, k)
	}
	slices.Sort(req.EnvKeys)
	report, err := client.PreflightNewApp(ctx, req)
	if err != nil {
		return nil
	}
	failed, warnings := splitPreflight(report.Checks)
	for _, w := range warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	if len(failed) == 0 {
		return nil
	}
	return newValidationError("nothing was created, preflight failed:\n  %s\nfix it and run again, or add --skip-preflight to create anyway", strings.Join(failed, "\n  "))
}

// splitPreflight renders the failing and warning checks. Wrong DNS only delays the certificate, so it warns.
func splitPreflight(checks []apiclient.PreflightCheck) (failed, warnings []string) {
	for _, c := range checks {
		line := sanitizeServerText(c.Name + ": " + c.Reason)
		if c.Fix != "" {
			line += " Fix: " + sanitizeServerText(c.Fix)
		}
		switch {
		case c.Status == "warn" || (c.Status == "fail" && strings.HasPrefix(c.ID, "dns:")):
			warnings = append(warnings, line)
		case c.Status == "fail":
			failed = append(failed, line)
		}
	}
	return failed, warnings
}
