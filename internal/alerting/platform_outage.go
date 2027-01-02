package alerting

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/outage"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// outageNoticeFresh bounds how long after the settle delay an outage is still worth reporting.
	outageNoticeFresh = time.Hour
	outageNoticeApps  = 10
)

// OutageNotice is the state one pass of the reboot and restart notice reads.
type OutageNotice struct {
	Marks      NoticeMarks
	Send       NoticeSend
	ChannelIDs []string
	Settle     time.Duration
}

// DueOutage returns the newest reboot or restart whose settle delay has passed and is still fresh.
func DueOutage(list []store.Outage, settle time.Duration, now time.Time) (store.Outage, bool) {
	// ref: ba10aaa7c52d
	var best store.Outage
	var bestEnd time.Time
	for _, o := range list {
		if o.Kind != outage.KindReboot && o.Kind != outage.KindRestart {
			continue
		}
		end, err := time.Parse(time.RFC3339, o.EndedAt)
		if err == nil && end.After(bestEnd) {
			best, bestEnd = o, end
		}
	}
	age := now.Sub(bestEnd)
	return best, !bestEnd.IsZero() && age >= settle && age <= settle+outageNoticeFresh
}

// Notify sends the notice for o once.
func (n OutageNotice) Notify(ctx context.Context, o store.Outage, appsNotBack []string) error {
	return sendOnce(ctx, n.Marks, n.Send, n.ChannelIDs, "outage-"+o.ID, OutageMessage(o, appsNotBack))
}

// OutageMessage is the text of a reboot or restart notice.
func OutageMessage(o store.Outage, appsNotBack []string) string {
	what := "the control plane restarted"
	if o.Kind == outage.KindReboot {
		what = "the server rebooted"
	}
	from, _ := time.Parse(time.RFC3339, o.StartedAt)
	to, _ := time.Parse(time.RFC3339, o.EndedAt)
	lines := []string{
		"Levelrail is back: " + what + ".",
		fmt.Sprintf("Down for about %s, from %s.", to.Sub(from).Round(time.Second), from.UTC().Format("2006-01-02 15:04 UTC")),
	}
	switch {
	case len(appsNotBack) == 0:
		lines = append(lines, "All apps that were running are back.")
	case len(appsNotBack) > outageNoticeApps:
		lines = append(lines, fmt.Sprintf("Apps not back: %s and %d more.", strings.Join(appsNotBack[:outageNoticeApps], ", "), len(appsNotBack)-outageNoticeApps))
	default:
		lines = append(lines, "Apps not back: "+strings.Join(appsNotBack, ", ")+".")
	}
	return strings.Join(lines, "\n")
}
