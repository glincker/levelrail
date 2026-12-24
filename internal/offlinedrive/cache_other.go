//go:build !linux

package offlinedrive

import "os"

func dropCache(*os.File) {}

// ref: bdad1ae2e2b5
