//go:build unix

package adopt

import "syscall"

// openFlags refuses a final symlink and never blocks on a pipe.
const openFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
