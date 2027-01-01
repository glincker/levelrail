package backup

import (
	"bytes"
	"io"
)

// tarTail completes a tar whose end marker stops mid block, as pg_basebackup 14
// writes it: busybox tar rejects that. A cut without an end marker is left as is.
type tarTail struct {
	r          io.Reader
	size       int64
	zeros      int64
	pad        int
	padStarted bool
}

func completeTarTail(r io.Reader) io.Reader { return &tarTail{r: r} }

func (t *tarTail) Read(p []byte) (int, error) {
	// ref: b1961c14576e
	if t.padStarted {
		if t.pad == 0 {
			return 0, io.EOF
		}
		n := min(len(p), t.pad)
		clear(p[:n])
		t.pad -= n
		return n, nil
	}
	n, err := t.r.Read(p)
	t.size += int64(n)
	if kept := len(bytes.TrimRight(p[:n], "\x00")); kept > 0 {
		t.zeros = int64(n - kept)
	} else {
		t.zeros += int64(n)
	}
	if err != io.EOF {
		return n, err
	}
	t.padStarted = true
	if rem := t.size % tarBlockBytes; rem != 0 && t.zeros >= tarBlockBytes+rem {
		t.pad = int(tarBlockBytes - rem)
	}
	return n, nil
}
