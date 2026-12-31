package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// copyDefinition is create --from: the source monitor's definition with the given flags on top,
// and a note naming what could not be copied. Header values and step bodies are never readable.
func (f *monitorFlags) copyDefinition(ctx context.Context, c *Client, from string, kind *string, set map[string]bool) (apiclient.Monitor, string, error) {
	none := apiclient.Monitor{}
	id, err := resolveMonitor(ctx, c, from)
	if err != nil {
		return none, "", err
	}
	list, err := c.ListMonitors(ctx)
	if err != nil {
		return none, "", monitorsError(cliProg, "list monitors", err)
	}
	i := slices.IndexFunc(list, func(m apiclient.Monitor) bool { return m.ID == id })
	if i < 0 {
		return none, "", newValidationError("--from: monitor %q not found", from)
	}
	m := list[i]
	if set["kind"] && *kind != m.Kind {
		return none, "", newValidationError("--from copies a %s monitor, --kind cannot change it", m.Kind)
	}

	var lost []string
	if len(m.HeaderNames) > 0 && !set["header"] {
		lost = append(lost, "headers "+strings.Join(m.HeaderNames, ", "))
	}
	if !set["steps-file"] {
		for j, s := range m.Steps {
			if len(s.HeaderNames) > 0 {
				lost = append(lost, fmt.Sprintf("step %s headers %s", s.Name, strings.Join(s.HeaderNames, ", ")))
			}
			if s.HasBody {
				lost = append(lost, fmt.Sprintf("step %s body", s.Name))
			}
			m.Steps[j].Headers, m.Steps[j].HeaderNames, m.Steps[j].Body, m.Steps[j].HasBody = nil, nil, nil, false
		}
	}
	m.ID, m.PingPath, m.State, m.Enabled, m.CreatedAt = "", "", "", nil, time.Time{}
	m.Headers, m.HeaderNames = nil, nil

	patch, err := f.patch(set, false)
	if err != nil {
		return none, "", err
	}
	b, err := json.Marshal(patch)
	if err != nil {
		return none, "", fmt.Errorf("encode flags: %w", err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return none, "", fmt.Errorf("apply flags: %w", err)
	}
	fields, replies := parseReplyChecks(f.jsonFields, f.replyHeaders)
	if set["json-field"] {
		m.JSON = fields
	}
	if set["response-header"] {
		m.ResponseHeaders = replies
	}
	if set["steps-file"] {
		if m.Steps, err = readMonitorSteps(f.stepsFile); err != nil {
			return none, "", err
		}
	}
	if set["status-link"] {
		m.StatusLink = f.statusLink
	}
	if set["link-confirm"] {
		m.LinkConfirmFailures = f.linkConfirm
	}
	if set["link-recovery"] {
		m.LinkRecoverySeconds = int(f.linkRecovery / time.Second)
	}

	if len(lost) == 0 {
		return m, "", nil
	}
	return m, fmt.Sprintf("warning: not copied, set again with monitors edit: %s", strings.Join(lost, "; ")), nil
}

// setAllMonitors pauses or resumes every monitor not already in that state, one call each.
func setAllMonitors(ctx context.Context, c *Client, verb string, enabled bool) (any, []string, error) {
	list, err := c.ListMonitors(ctx)
	if err != nil {
		return nil, nil, monitorsError(cliProg, "list monitors", err)
	}
	done := []string{}
	var failed []error
	for _, m := range list {
		// A missing flag means enabled.
		if (m.Enabled == nil || *m.Enabled) == enabled {
			continue
		}
		if _, err := c.SetMonitorEnabled(ctx, m.ID, enabled); err != nil {
			failed = append(failed, fmt.Errorf("%s (%s): %w", m.Name, m.ID, err))
			continue
		}
		done = append(done, m.Name)
	}
	if len(failed) > 0 {
		return nil, nil, fmt.Errorf("%d %sd, %d failed: %w", len(done), verb, len(failed), errors.Join(failed...))
	}
	return map[string][]string{verb + "d": done}, done, nil
}
