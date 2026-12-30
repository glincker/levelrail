//go:build !darwin

package main

func isDataless(string) bool { return false }

// ref: 8f2832c96a2f
