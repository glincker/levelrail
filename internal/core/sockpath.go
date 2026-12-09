//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// maxSockPath stays under the smallest unix socket path limit (103 bytes on darwin).
const maxSockPath = 100

// socketPath returns the engine socket location. A long data directory would exceed the unix
// path limit, so a short owner-only temp directory is used instead.
func socketPath(dir string) (string, func(), error) {
	// ref: 7d2e94b05c1a
	p := filepath.Join(dir, "engine.sock")
	_ = os.Remove(p)
	if len(p) <= maxSockPath {
		return p, func() {}, nil
	}
	tmp, err := os.MkdirTemp("", "lrc")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(tmp, "e.sock"), func() { _ = os.RemoveAll(tmp) }, nil
}

// tailBuffer keeps the first bytes the engine writes so a failed start can be explained.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuffer) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if room := t.max - len(t.buf); room > 0 {
		t.buf = append(t.buf, b[:min(room, len(b))]...)
	}
	return len(b), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}
