//go:build !linux

package docker

// Only a Linux host shares its tmpfs with the daemon, so elsewhere this fails closed.
func isMemoryBacked(string) (bool, error) { return false, errSecretFilesHost }

// ref: 28f21539997c
