//go:build windows

package offlinedrive

import "os"

const nonBlock = 0

func deviceOf(os.FileInfo) (uint64, bool) { return 0, false }

func freeBytes(string) (uint64, bool) { return 0, false }

// ref: 058afd27b932
