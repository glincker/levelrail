package main

import "flag"

// alertNoiseFlags are the per-rule noise control flags shared by
// "apps alerts create" and "apps alerts update".
type alertNoiseFlags struct {
	severity, flapWindow           string
	escalateChannel, escalateAfter string
	runbook, action                string
	consecutive, flapMax           int
	labels                         stringList
}

const alertNoiseFlagsUsage = `  --severity string                    info, warning (default) or critical; used by silences and shown in history
  --consecutive-failures int           evaluation ticks the condition must hold in a row before firing (default: APP_ALERT_CONSECUTIVE_FAILURES)
  --flap-threshold int                 fires within --flap-window that mark the rule flapping (default: APP_ALERT_FLAP_THRESHOLD)
  --flap-window string                 window for --flap-threshold, e.g. "30m" (default: APP_ALERT_FLAP_WINDOW)
  --escalate-channel-id ID             second channel that also gets the alert if it stays unread (needs --escalate-after)
  --escalate-after string              how long a firing alert may stay unread before escalating, e.g. "15m"
  --runbook string                     URL or short note shown in the notification and the Inbox item
  --action string                      run once when the rule fires: restart_app, redeploy_app or run_cleanup (off until alerts.rule_actions is on)
  --label key=value                    label a silence can match (repeatable)
`

func registerAlertNoiseFlags(fs *flag.FlagSet) *alertNoiseFlags {
	n := &alertNoiseFlags{}
	fs.StringVar(&n.severity, "severity", "", "info, warning or critical")
	fs.IntVar(&n.consecutive, "consecutive-failures", 0, "ticks the condition must hold in a row before firing")
	fs.IntVar(&n.flapMax, "flap-threshold", 0, "fires within --flap-window that mark the rule flapping")
	fs.StringVar(&n.flapWindow, "flap-window", "", "window for --flap-threshold, e.g. \"30m\"")
	fs.StringVar(&n.escalateChannel, "escalate-channel-id", "", "second channel that also gets the alert if it stays unread")
	fs.StringVar(&n.escalateAfter, "escalate-after", "", "how long a firing alert may stay unread before escalating, e.g. \"15m\"")
	fs.StringVar(&n.runbook, "runbook", "", "URL or short note shown in the notification and the Inbox item")
	fs.StringVar(&n.action, "action", "", "restart_app, redeploy_app or run_cleanup")
	fs.Var(&n.labels, "label", "label a silence can match, key=value (repeatable)")
	return n
}

func (n *alertNoiseFlags) apply(req *createAlertRuleRequest) error {
	labels, err := labelMap(n.labels)
	if err != nil {
		return err
	}
	req.Severity, req.Labels = n.severity, labels
	req.ConsecutiveFailures, req.FlapThreshold, req.FlapWindow = n.consecutive, n.flapMax, n.flapWindow
	req.EscalateChannelID, req.EscalateAfter = n.escalateChannel, n.escalateAfter
	req.Runbook, req.Action = n.runbook, n.action
	return nil
}
