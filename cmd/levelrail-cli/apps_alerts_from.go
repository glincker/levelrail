package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// copyAlertRule fills every create flag the caller left unset from an existing
// rule of the same app. The legacy raw webhook is a secret and is never copied.
func copyAlertRule(ctx context.Context, c *Client, fs *flag.FlagSet, app, from string, stderr io.Writer) (domainResource string, err error) {
	rules, err := c.ListAlertRules(ctx, app)
	if err != nil {
		return "", fmt.Errorf("list alert rules for app %q: %w", app, err)
	}
	var matches []alertRuleResource
	for _, r := range rules {
		if r.ID == from {
			matches = []alertRuleResource{r}
			break
		}
		if r.Name == from {
			matches = append(matches, r)
		}
	}
	if len(matches) != 1 {
		return "", newValidationError("--from %q matches %d rules of app %q, give a rule id (see \"apps alerts list\")", from, len(matches), app)
	}
	src := matches[0]
	if src.LogRule != nil {
		return "", newValidationError("--from cannot copy a log rule")
	}

	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	enabled := src.Enabled
	if src.OwnEnabled != nil {
		enabled = *src.OwnEnabled
	}
	values := map[string]string{
		"name":                    src.Name + " (copy)",
		"kind":                    src.Kind,
		"metric":                  src.Metric,
		"comparator":              src.Comparator,
		"for-duration":            src.ForDuration,
		"restart-window":          src.RestartWindow,
		"scheduled-task-id":       src.ScheduledTaskID,
		"backup-resource-kind":    src.BackupResourceKind,
		"backup-database-name":    src.BackupDatabaseName,
		"backup-volume-name":      src.BackupVolumeName,
		"channel-id":              src.ChannelID,
		"severity":                src.Severity,
		"flap-window":             src.FlapWindow,
		"escalate-channel-id":     src.EscalateChannelID,
		"escalate-after":          src.EscalateAfter,
		"runbook":                 src.Runbook,
		"action":                  src.Action,
		"database":                "",
		"threshold":               nonZero(src.Threshold),
		"restart-count-threshold": nonZero(float64(src.RestartCountThreshold)),
		"consecutive-failures":    nonZero(float64(src.ConsecutiveFailures)),
		"flap-threshold":          nonZero(float64(src.FlapThreshold)),
	}
	if db, ok := strings.CutPrefix(src.ResourceID, "database:"); ok && src.Kind == "threshold" {
		values["database"] = db
	}
	if src.SLO != nil {
		values["slo"] = nonZero(src.SLO.Target)
		values["slo-latency-ms"] = nonZero(src.SLO.LatencyMs)
	}
	if !enabled {
		values["disabled"] = "true"
	}
	for name, v := range values {
		if v == "" || set[name] {
			continue
		}
		if err := fs.Set(name, v); err != nil {
			return "", fmt.Errorf("copy --%s from rule %q: %w", name, src.ID, err)
		}
	}
	if !set["label"] {
		for k, v := range src.Labels {
			if k == "disabled_reason" {
				continue
			}
			if err := fs.Set("label", k+"="+v); err != nil {
				return "", fmt.Errorf("copy label %q from rule %q: %w", k, src.ID, err)
			}
		}
	}
	if src.NotifyURL != "" && src.ChannelID == "" && !set["channel-id"] && !set["notify-url"] {
		_, _ = fmt.Fprintln(stderr, "warning: the source rule's own webhook is not copied, pass --channel-id or --notify-url")
	}
	if strings.HasPrefix(src.ResourceID, "domain:") {
		return src.ResourceID, nil
	}
	return "", nil
}

func nonZero(v float64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}
