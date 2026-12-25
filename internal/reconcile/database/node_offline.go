package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
)

// ReasonNodeOffline is the Ready=False reason for a database whose node has no live agent connection.
const ReasonNodeOffline = "NodeOffline"

// NodeOfflineController stands in for a database's Controller while its node cannot be reached, so
// the stored status stops claiming the database is Ready. It touches nothing on the node.
type NodeOfflineController struct {
	dbName   string
	nodeName string
	since    time.Time
	now      func() time.Time
}

// NewNodeOfflineController builds the stand-in. since is when the node was last seen, zero when unknown.
func NewNodeOfflineController(dbName, nodeName string, since time.Time) *NodeOfflineController {
	// ref: 377a4012fc79
	return &NodeOfflineController{dbName: dbName, nodeName: nodeName, since: since, now: time.Now}
}

// Name matches the real controller so the condition replaces its status row.
func (c *NodeOfflineController) Name() string { return ControllerName(c.dbName) }

// Reconcile implements reconcile.Controller.
func (c *NodeOfflineController) Reconcile(context.Context) (reconcile.Result, error) {
	msg := fmt.Sprintf("node %s is offline", c.nodeName)
	if !c.since.IsZero() {
		msg += fmt.Sprintf(" for %s", c.now().Sub(c.since).Round(time.Second))
	}
	msg += ": the database and its data stay on it and cannot be managed until the agent reconnects"
	return notReady(ReasonNodeOffline, errors.New(msg)), nil
}
