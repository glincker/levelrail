package api

import (
	"context"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// settleGate holds one pending nudge per topic, so a burst of writes sends one.
type settleGate struct {
	pending [changeTopicCount]atomic.Bool
	// lastSent is the unix nanosecond time of each topic's last nudge.
	lastSent [changeTopicCount]atomic.Int64
}

const (
	settleFloor = 50 * time.Millisecond
	settleCeil  = 5 * time.Second
	minGapCeil  = time.Minute
)

// clampSettle bounds the delay because env seeds are parsed but not range checked.
func clampSettle(d time.Duration) time.Duration {
	return min(max(d, settleFloor), settleCeil)
}

// clampMinGap bounds the per topic gap; zero turns it off.
func clampMinGap(d time.Duration) time.Duration {
	return min(max(d, 0), minGapCeil)
}

// settledPublish nudges t after the settle delay, giving the writing transaction time to commit.
func (rt *Router) settledPublish(t changeTopic) {
	// ref: 7712b7b7d753
	if !rt.settle.pending[t].CompareAndSwap(false, true) {
		return
	}
	set := rt.changesSettings()
	ctx := context.Background()
	delay := clampSettle(set.Duration(ctx, runtimesettings.KeyChangesStreamSettle))
	// The gap keeps a long run of writes from becoming a refetch per settle delay.
	if wait := time.Duration(rt.settle.lastSent[t].Load()) + clampMinGap(set.Duration(ctx, runtimesettings.KeyChangesStreamMinGap)) - time.Duration(time.Now().UnixNano()); wait > delay {
		delay = wait
	}
	time.AfterFunc(delay, func() {
		rt.settle.lastSent[t].Store(time.Now().UnixNano())
		rt.settle.pending[t].Store(false)
		rt.changes.Publish(t, "")
	})
}

// NoteStoreChange nudges open dashboards after a store write of the given family.
func (rt *Router) NoteStoreChange(k store.ChangeKind) {
	switch k {
	case store.ChangeDeploys:
		rt.settledPublish(changeDeploys)
	case store.ChangeBuilds:
		rt.settledPublish(changeBuilds)
	case store.ChangePipelines:
		rt.settledPublish(changePipelines)
	case store.ChangeBackups:
		rt.settledPublish(changeBackups)
	case store.ChangeCertificates:
		rt.settledPublish(changeCertificates)
	case store.ChangeIncidents:
		rt.settledPublish(changeIncidents)
	case store.ChangeScheduledTasks:
		rt.settledPublish(changeScheduledTasks)
	case store.ChangeDomains:
		rt.settledPublish(changeDomains)
	}
}

// NoteInboxChange nudges open dashboards after an alert history row or an inbox read mark.
func (rt *Router) NoteInboxChange() { rt.settledPublish(changeInbox) }

// NoteInboxItem sends the new item id to the callers the inbox topic reaches. With no app
// name on the event, the stream shows it only to callers that read the whole inbox.
func (rt *Router) NoteInboxItem(id string) {
	rt.changes.publish(changeInbox, "", &changeDetail{Type: "inbox.item", ResourceID: id, Status: http.StatusCreated})
}
