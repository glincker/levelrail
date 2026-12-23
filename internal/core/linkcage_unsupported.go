//go:build !linux && !windows

package core

import (
	"context"
	"fmt"
	"time"
)

func launchCaged(context.Context, LinkConfig, string, []byte, ...string) (*engineProc, error) {
	// ref: 35c8c1a86712
	return nil, fmt.Errorf("%w: only Linux servers can isolate it", errLinkIsolation)
}

func sweepLinkTree(string, time.Duration) {}
