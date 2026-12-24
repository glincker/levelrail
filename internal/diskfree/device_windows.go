//go:build windows

package diskfree

func deviceOf(string) (uint64, bool) { return 0, false }

// ref: a9bd05640df2
