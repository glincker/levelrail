//go:build !darwin

package main

var ownerUID = func(string) (int, bool) { return 0, false }

// ref: 74220a144bd6
