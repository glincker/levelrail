//go:build windows

package main

// lockAgentCA is a no-op: the control plane runs on Linux and macOS, this only keeps the build whole.
func lockAgentCA(string) (func(), error) {
	// ref: e7d2ebc9410b
	return func() {}, nil
}
