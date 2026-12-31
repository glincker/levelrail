package api

import (
	"net/http"
	"os"
	"strconv"
	"time"
)

// streamWriteTimeoutEnv seeds the per-flush write deadline for live streams.
const streamWriteTimeoutEnv = "APP_STREAM_WRITE_TIMEOUT_SECONDS"

// defaultStreamWriteTimeout is generous for slow links; a peer that accepts no bytes for this long is gone.
const defaultStreamWriteTimeout = 30 * time.Second

func streamWriteTimeout() time.Duration {
	// ref: 67d66683abdc
	if n, err := strconv.Atoi(os.Getenv(streamWriteTimeoutEnv)); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return defaultStreamWriteTimeout
}

// deadlineFlusher bounds how long a flush may block on a peer that stopped reading.
// The deadline is cleared after the flush so an idle stream never trips a stale one.
type deadlineFlusher struct {
	rc      *http.ResponseController
	flusher http.Flusher
	timeout time.Duration
}

func newDeadlineFlusher(w http.ResponseWriter, f http.Flusher, timeout time.Duration) http.Flusher {
	return deadlineFlusher{rc: http.NewResponseController(w), flusher: f, timeout: timeout}
}

func (d deadlineFlusher) Flush() {
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.timeout))
	d.flusher.Flush()
	_ = d.rc.SetWriteDeadline(time.Time{})
}

// deadlineWriter gives every write its own deadline, so a slow but live peer can take a large
// download for hours while a stalled one is cut. A slow source never trips it.
type deadlineWriter struct {
	rc      *http.ResponseController
	w       http.ResponseWriter
	timeout time.Duration
}

func newDeadlineWriter(w http.ResponseWriter, timeout time.Duration) deadlineWriter {
	d := deadlineWriter{rc: http.NewResponseController(w), w: w, timeout: timeout}
	_ = d.rc.SetWriteDeadline(time.Time{})
	return d
}

func (d deadlineWriter) Write(p []byte) (int, error) {
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.timeout))
	n, err := d.w.Write(p)
	_ = d.rc.SetWriteDeadline(time.Time{})
	return n, err
}

// Flush sends the buffered tail under the same deadline.
func (d deadlineWriter) Flush() {
	_ = d.rc.SetWriteDeadline(time.Now().Add(d.timeout))
	_ = d.rc.Flush()
	_ = d.rc.SetWriteDeadline(time.Time{})
}
