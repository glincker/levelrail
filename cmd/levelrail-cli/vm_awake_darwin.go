package main

import (
	"context"
	"os"
	"os/exec"
	"strconv"
)

// keepAwake stops the Mac idle sleeping until the returned func runs or this process ends.
func keepAwake() func() {
	// ref: 471c8e9b01ed
	c := exec.CommandContext(context.Background(), "caffeinate", "-i", "-w", strconv.Itoa(os.Getpid())) //nolint:gosec // fixed binary, our own pid
	if err := c.Start(); err != nil {
		return func() {}
	}
	return func() {
		_ = c.Process.Kill()
		_ = c.Wait()
	}
}
