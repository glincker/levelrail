package nodemove

import (
	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/store"
)

// Event reports that a move or drain started or ended. Exactly one of Move and Drain is set.
type Event struct {
	Type  string
	Move  *store.NodeMove
	Drain *store.NodeDrain
}

// Data is the public payload: ids, names and status only. Error and step
// texts stay out because they can quote command output.
func (e Event) Data() map[string]any {
	// ref: b899c02fa2ab
	if d := e.Drain; d != nil {
		return map[string]any{
			"drain_id": d.ID, "node_id": d.NodeID, "target_node_id": d.TargetNodeID,
			"status": d.Status, "blocked": len(d.Blocked),
		}
	}
	m := e.Move
	if m == nil {
		return map[string]any{}
	}
	return map[string]any{
		"move_id": m.ID, "kind": m.Kind, "resource": m.Resource, "from_node_id": m.FromNodeID,
		"to_node_id": m.ToNodeID, "drain_id": m.DrainID, "stateful": m.Stateful, "status": m.Status,
	}
}

// WithNotify observes starts and ends. f runs on the runner's goroutine after
// the state is saved, so it must not block.
func WithNotify(f func(Event)) Option { return func(r *Runner) { r.notify = f } }

func (r *Runner) emitMove(typ string, m store.NodeMove) {
	if r.notify != nil {
		r.notify(Event{Type: typ, Move: &m})
	}
}

func (r *Runner) emitDrain(typ string, d store.NodeDrain) {
	if r.notify != nil {
		r.notify(Event{Type: typ, Drain: &d})
	}
}

// endType names how a finished move ended.
func endType(m store.NodeMove) string {
	switch {
	case m.Status != store.NodeMoveStatusRolledBack:
		return eventtypes.MoveFinished
	case CancelRequested(m):
		return eventtypes.MoveCanceled
	}
	return eventtypes.MoveRolledBack
}
