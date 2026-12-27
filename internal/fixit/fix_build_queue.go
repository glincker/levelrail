package fixit

import (
	"context"
	"fmt"
	"time"
)

// BuildQueueResumeFixID resumes a build queue that stayed paused or draining.
const BuildQueueResumeFixID = "builds.queue.resume"

// BuildQueueHold is who holds the build queue, why and for how long.
type BuildQueueHold struct {
	// Overdue is true once the hold passed the warning setting.
	Overdue bool
	State   string
	// Reason names who held the queue and why.
	Reason string
	Since  time.Time
}

// BuildQueueDeps reads the queue switch and resumes it.
type BuildQueueDeps struct {
	Hold   func(ctx context.Context) (BuildQueueHold, error)
	Resume func(ctx context.Context, actor string) error
	// Needs is the ability of the queue's own resume action.
	Needs string
}

// BuildQueueResumeFix resumes a held build queue when a person asks.
func BuildQueueResumeFix(d BuildQueueDeps) Fix {
	// ref: a5db94f986b6
	return Fix{
		ID: BuildQueueResumeFixID, CheckID: "build_queue", Subject: "builds", Kind: KindAuto,
		Title: "Resume the build queue",
		Why:   "New builds and webhook deploys wait in the queue until someone resumes it.",
		// A person held the queue on purpose, so only a person lets it go.
		Risk: RiskRestarts, Reversible: true, NoStanding: true, Needs: d.Needs,
		Detect: func(ctx context.Context) (Applicability, error) {
			h, err := d.Hold(ctx)
			if err != nil {
				return Applicability{}, err
			}
			a := Applicability{Detail: "the build queue is not held past its warning time", Signature: "ok", Changes: []Change{}}
			if !h.Overdue {
				return a, nil
			}
			a.Failing = true
			a.Detail = fmt.Sprintf("%s, held since %s", h.Reason, h.Since.UTC().Format(time.RFC3339))
			a.Signature = h.State + "@" + h.Since.UTC().Format(time.RFC3339Nano)
			a.Changes = []Change{
				{Label: "Resume the build queue", Detail: a.Detail},
				{Label: "Waiting builds and deploys start", Detail: "check first that the reason for holding them is over"},
				{Label: "To undo", Detail: "pause the queue again on the Deployments page"},
			}
			a.Targets = 1
			return a, nil
		},
		Run: func(ctx context.Context, in Input) error {
			if d.Resume == nil {
				return ErrCannotFixHere
			}
			if err := d.Resume(ctx, in.Actor); err != nil {
				return fmt.Errorf("resume the build queue: %w", err)
			}
			return nil
		},
	}
}
