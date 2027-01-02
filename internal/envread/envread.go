// Package envread reads typed settings from the environment, falling back when a value is unset or not positive.
package envread

import (
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/envnum"
)

// Duration returns the positive duration in key, or def.
func Duration(key string, def time.Duration) time.Duration {
	// ref: 6185b4041dc0
	return envnum.DurationPos(strings.TrimSpace(os.Getenv(key)), def)
}

// Int returns the positive integer in key, or def.
func Int(key string, def int) int {
	return envnum.IntPos(strings.TrimSpace(os.Getenv(key)), def)
}
