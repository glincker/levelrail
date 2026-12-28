package hostactions

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// Power actions and their limits. The delay floor leaves time to cancel.
const (
	PowerReboot   = "reboot"
	PowerShutdown = "shutdown"

	MinDelayMinutes = 1
	MaxDelayMinutes = 1440

	scheduledFile = "/run/systemd/shutdown/scheduled"
)

// PowerPlan is what a restart or shutdown will run.
type PowerPlan struct {
	Action       string `json:"action"`
	DelayMinutes int    `json:"delay_minutes"`
	Command      string `json:"command"`
}

// Scheduled is a pending restart or shutdown.
type Scheduled struct {
	Action string    `json:"action"`
	At     time.Time `json:"at"`
}

// PlanPower validates a restart or shutdown without running it.
func PlanPower(h Host, action string, delay int) (PowerPlan, error) {
	// ref: d0e6be8c137b
	if err := available(h); err != nil {
		return PowerPlan{}, err
	}
	flag := ""
	switch action {
	case PowerReboot:
		flag = "-r"
	case PowerShutdown:
		flag = "-P"
	default:
		return PowerPlan{}, refuse("action must be reboot or shutdown")
	}
	if delay < MinDelayMinutes || delay > MaxDelayMinutes {
		return PowerPlan{}, refuse("delay_minutes must be between %d and %d", MinDelayMinutes, MaxDelayMinutes)
	}
	if pending, err := exists(h, SSHPendingMarker); err != nil || pending {
		return PowerPlan{}, refuse("an SSH change is waiting to be confirmed; confirm or roll it back first")
	}
	return PowerPlan{Action: action, DelayMinutes: delay, Command: "shutdown " + flag + " +" + strconv.Itoa(delay)}, nil
}

// RunPower schedules a planned restart or shutdown.
func RunPower(ctx context.Context, h Host, p PowerPlan) error {
	// An SSH apply in flight must not slip past the pending check.
	sshMu.Lock()
	defer sshMu.Unlock()
	plan, err := PlanPower(h, p.Action, p.DelayMinutes)
	if err != nil {
		return err
	}
	_, err = h.Run(ctx, binShutdown, strings.Fields(plan.Command)[1:]...)
	return err
}

// CancelPower drops a pending restart or shutdown.
func CancelPower(ctx context.Context, h Host) error {
	if err := available(h); err != nil {
		return err
	}
	_, err := h.Run(ctx, binShutdown, "-c")
	return err
}

// PendingPower reads systemd's scheduled shutdown file; nil means none.
func PendingPower(h Host) *Scheduled {
	if h == nil {
		return nil
	}
	raw, err := h.Read(scheduledFile)
	if err != nil {
		return nil
	}
	var usec int64
	mode := ""
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "USEC":
			usec, _ = strconv.ParseInt(v, 10, 64)
		case "MODE":
			mode = v
		}
	}
	if usec <= 0 {
		return nil
	}
	action := PowerShutdown
	if strings.Contains(mode, "reboot") {
		action = PowerReboot
	}
	return &Scheduled{Action: action, At: time.UnixMicro(usec).UTC()}
}
