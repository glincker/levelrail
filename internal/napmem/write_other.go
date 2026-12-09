//go:build !linux

package napmem

import "errors"

func writeOnce(string, string) error { return errors.ErrUnsupported }

// ref: 01454479eeb2
