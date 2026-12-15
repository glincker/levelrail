package cloudflarehub

import (
	"context"
	"errors"
	"strings"
)

// ManagedMarker is written into a comment or tag field of resources Levelrail creates.
const ManagedMarker = "managed-by: levelrail"

// ErrNotManaged means Levelrail did not create the resource, so edits and deletes need force.
var ErrNotManaged = errors.New("this Cloudflare resource was not created by Levelrail; repeat with force to change it anyway")

// Ownership is the local record for resources that have no comment or tag field.
type Ownership interface {
	IsOwned(ctx context.Context, resource, id string) (bool, error)
	MarkOwned(ctx context.Context, resource, id string) error
}

// WithMarker appends the marker to a comment once.
func WithMarker(comment string) string {
	// ref: bf21e4924aea
	if strings.Contains(comment, ManagedMarker) {
		return comment
	}
	if comment == "" {
		return ManagedMarker
	}
	return comment + " " + ManagedMarker
}

// HasMarker reports whether a comment or any tag carries the marker.
func HasMarker(comment string, tags []string) bool {
	if strings.Contains(comment, ManagedMarker) {
		return true
	}
	for _, t := range tags {
		if strings.Contains(t, ManagedMarker) {
			return true
		}
	}
	return false
}

// Guard refuses a change to something Levelrail did not create unless force is set.
// A nil record store means only the marker counts.
func Guard(ctx context.Context, rec Ownership, resource, id, comment string, tags []string, force bool) error {
	if force || HasMarker(comment, tags) {
		return nil
	}
	if rec != nil {
		owned, err := rec.IsOwned(ctx, resource, id)
		if err != nil {
			return err
		}
		if owned {
			return nil
		}
	}
	return ErrNotManaged
}
