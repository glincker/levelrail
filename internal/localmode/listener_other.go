//go:build !windows && !linux && !darwin

package localmode

import (
	"context"
	"errors"
)

func ownsLoopbackPort(context.Context, State, int) (bool, error) {
	return false, errors.New("listener ownership cannot be checked on this platform")
}
