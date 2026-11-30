//go:build windows

package agent

// syncDir does nothing on Windows. FlushFileBuffers on a directory handle
// opened for reading fails with access denied, which after enrollment would
// spend the join token on an identity the agent then refuses to use. NTFS
// journals the rename itself, so the rename is durable without it (ADR 093).
func syncDir(string) error { return nil }
