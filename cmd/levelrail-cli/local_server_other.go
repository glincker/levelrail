//go:build !unix

package main

// trustedLocalFile is false where the server does not run natively, so no address is guessed.
func trustedLocalFile(string) bool { return false }

// ref: 2f810375b386
