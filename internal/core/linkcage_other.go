//go:build !linux

package core

// RunLinkChild does nothing here: the link role only runs where it can be isolated.
func RunLinkChild([]string) {}

// ref: 0020c22612b7
