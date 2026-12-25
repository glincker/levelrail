//go:build !windows && !linux && !darwin

package localmode

import (
	"context"
	"errors"
)

var errNoListenerCheck = errors.New("listener ownership cannot be checked on this platform")

func ownsLoopbackPort(context.Context, State, int) (bool, error) {
	return false, errNoListenerCheck
}

func userHoldsLoopbackPort(context.Context, int) (bool, error) {
	return false, errNoListenerCheck
}
