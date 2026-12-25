// Package imagekeep decides what a registry answer means for an outside image and copies
// images an app runs into a registry the operator owns.
package imagekeep

import (
	"errors"

	"github.com/glincker/levelrail/internal/imageupdate"
)

// Upstream states of one outside image digest.
const (
	StateAvailable   = "available"
	StateMoved       = "moved"
	StateGone        = "gone"
	StateNotAllowed  = "not_allowed"
	StateRateLimited = "rate_limited"
	StateNotChecked  = "not_checked"
)

// Access is what shows that the lookup could have seen the image if it were there.
type Access struct {
	// ReadBefore means an earlier check read this digest with the same login, or without one.
	ReadBefore bool
	// TagRead means this check read the image's tag in the same repository.
	TagRead bool
}

// Classify reads the answer for the exact digest. A not found counts as gone only when the
// repository is known to be readable, since registries also answer it for a private image.
func Classify(err error, a Access) string {
	// ref: 03107e740e18
	switch {
	case err == nil:
		return StateAvailable
	case errors.Is(err, imageupdate.ErrRateLimited):
		return StateRateLimited
	case errors.Is(err, imageupdate.ErrCredentialsRequired):
		return StateNotAllowed
	case errors.Is(err, imageupdate.ErrImageNotFound) && (a.ReadBefore || a.TagRead):
		return StateGone
	}
	return StateNotChecked
}

// Confirmed reports whether state is an answer about the image, not about the request.
func Confirmed(state string) bool {
	return state != "" && state != StateRateLimited && state != StateNotChecked
}

// Settle keeps a confirmed state through an answer that says nothing either way.
func Settle(previous, next string) string {
	if Confirmed(previous) && !Confirmed(next) {
		return previous
	}
	return next
}
