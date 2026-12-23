package core

import "sync/atomic"

// Image transfers and stateless move methods a preview reports.
const (
	MoveImageStream = "image_stream"
	MoveImagePull   = "image_pull"
	MoveImageNone   = "none"
)

// MovePreviewFacts is what the decider sees about one planned move.
type MovePreviewFacts struct {
	Stateful bool
	// DataMethod is how a stateful move carries its data.
	DataMethod   string
	HasImage     bool
	BuiltHere    bool
	TargetRemote bool
}

// MovePreviewPlan describes how the move would run.
type MovePreviewPlan struct {
	Method        string
	ImageTransfer string
	Downtime      bool
}

// MovePreviewDecider describes a move before it runs.
type MovePreviewDecider interface {
	DecideMovePreview(f MovePreviewFacts) MovePreviewPlan
}

var movePreviewDecider atomic.Pointer[MovePreviewDecider]

// MovePreviews returns the active decider.
func MovePreviews() MovePreviewDecider {
	// ref: f23b6fa23fb7
	if d := movePreviewDecider.Load(); d != nil {
		return *d
	}
	return basicMovePreviewDecider{}
}

// SetMovePreviewDecider installs a decider; nil restores the built-in one.
func SetMovePreviewDecider(d MovePreviewDecider) {
	if d == nil {
		movePreviewDecider.Store(nil)
		return
	}
	movePreviewDecider.Store(&d)
}

type basicMovePreviewDecider struct{}

// DecideMovePreview reports downtime only when data has to move while the resource is stopped.
func (basicMovePreviewDecider) DecideMovePreview(f MovePreviewFacts) MovePreviewPlan {
	transfer := MoveImageNone
	switch {
	case f.BuiltHere && f.TargetRemote:
		transfer = MoveImageStream
	case !f.BuiltHere && f.HasImage:
		transfer = MoveImagePull
	}
	plan := MovePreviewPlan{Method: transfer, ImageTransfer: transfer, Downtime: f.Stateful}
	if f.Stateful {
		plan.Method = f.DataMethod
	}
	return plan
}
