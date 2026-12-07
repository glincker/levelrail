package application

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// ReasonBuiltImageMissing is the Ready=False reason when an image this control
// plane built and kept local is gone from the node before its container exists.
const ReasonBuiltImageMissing = "BuiltImageMissing"

// LostImageVerdict is the control plane's answer about a missing desired image.
type LostImageVerdict struct {
	// BuiltHere is true only when a stored build attempt produced exactly this ref and never pushed it.
	BuiltHere bool
	// Next is one sentence on what happens now, appended to the condition message.
	Next string
}

// LostImageHandler judges a desired image missing from its node. It may queue
// one rebuild through the deploy path but must never build inline.
type LostImageHandler interface {
	BuiltImageLost(ctx context.Context, desired store.DesiredService) LostImageVerdict
}

// WithLostImageHandler lets the controller tell a removed local build apart
// from a registry pull problem. The func is read per create; nil disables it.
func WithLostImageHandler(f func() LostImageHandler) Option {
	// ref: 309e811c6ab2
	return func(c *Controller) { c.lostImages = f }
}

type builtImageMissingError struct {
	image string
	next  string
}

func (e *builtImageMissingError) Error() string {
	msg := "the built image " + e.image + " is no longer on this server, something removed it"
	if e.next != "" {
		msg += ". " + e.next
	}
	return msg
}

func isBuiltImageMissing(err error) bool {
	var lost *builtImageMissingError
	return errors.As(err, &lost)
}

// builtImageGone stops a create before the pull: a local build has no
// registry, so pulling its bare name would only reach Docker Hub and mislead.
func (c *Controller) builtImageGone(ctx context.Context, desired *store.DesiredService) error {
	if c.lostImages == nil || desired.ImageID == "" || desired.ImageIDRef != desired.Image {
		return nil
	}
	// A remote node's runtime cannot answer this, so it keeps the plain pull path.
	insp, ok := c.runtime.(docker.ImageInspector)
	if !ok {
		return nil
	}
	h := c.lostImages()
	if h == nil {
		return nil
	}
	id, err := insp.InspectImageID(ctx, desired.Image)
	if err != nil || id != "" {
		return nil
	}
	v := h.BuiltImageLost(ctx, *desired)
	if !v.BuiltHere {
		return nil
	}
	return &builtImageMissingError{image: desired.Image, next: v.Next}
}
