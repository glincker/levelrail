package docker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	dockerclient "github.com/moby/moby/client"
)

// LogLine is one demultiplexed, timestamped line of container log output.
type LogLine struct {
	// Stream is "stdout" or "stderr".
	Stream string
	// Timestamp is Docker's own recorded time for this line, parsed from
	// the log stream (Logs always requests Timestamps: true). Zero if the
	// line didn't parse as the expected "<timestamp> <message>" shape;
	// callers should fall back to their own clock in that case rather
	// than treating a parse failure as fatal.
	Timestamp time.Time
	Message   string
}

// LogReader is the optional capability of a runtime that can stream container logs.
type LogReader interface {
	Logs(ctx context.Context, containerID string, follow bool, since time.Time) (<-chan LogLine, <-chan error)
}

// Logs streams a container's log output, demultiplexed into a channel of
// individually stream-tagged, timestamped lines. Reads directly from the
// Docker Engine API's log endpoint, per the observability design rule.
func (c *Client) Logs(ctx context.Context, containerID string, follow bool, since time.Time) (<-chan LogLine, <-chan error) {
	out := make(chan LogLine)
	errCh := make(chan error, 1)

	opts := dockerclient.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Follow:     follow,
		Timestamps: true,
	}
	if !since.IsZero() {
		opts.Since = fmt.Sprintf("%d.%09d", since.Unix(), since.Nanosecond())
	}

	var reader *logStream
	tty, err := c.hasTTY(ctx, containerID)
	if err == nil {
		reader, err = c.openLogs(ctx, containerID, opts)
	}
	if err != nil {
		errCh <- fmt.Errorf("docker: logs %s: %w", containerID, err)
		close(out)
		close(errCh)
		return out, errCh
	}

	stdoutR, stdoutW := io.Pipe()
	stderrR, stderrW := io.Pipe()

	// An abandoned or timed out read must also unblock the copier stuck writing to a pipe nobody scans.
	unhook := context.AfterFunc(reader.ctx, func() {
		_ = stdoutR.CloseWithError(context.Cause(reader.ctx))
		_ = stderrR.CloseWithError(context.Cause(reader.ctx))
	})

	// stdcopy.StdCopy blocks reading from reader (the multiplexed HTTP
	// response body) until the stream ends; its two writers are the pipe
	// write ends the two scan goroutines below read from, one per stream.
	go func() {
		var copyErr error
		if tty {
			// A terminal merges both streams, so all of it counts as stdout.
			_, copyErr = io.Copy(stdoutW, reader)
		} else {
			_, copyErr = stdcopy.StdCopy(stdoutW, stderrW, reader)
		}
		_ = stdoutW.CloseWithError(copyErr)
		_ = stderrW.CloseWithError(copyErr)
	}()

	maxLine := logMaxLine()
	var wg sync.WaitGroup
	wg.Add(2)
	scan := func(stream string, r io.Reader) {
		defer wg.Done()
		err := readLines(r, maxLine, func(line string, truncated bool) bool {
			ts, message := parseLogLine(line)
			if truncated {
				message = strings.ToValidUTF8(message, "") + truncatedMark
			}
			select {
			case out <- LogLine{Stream: stream, Timestamp: ts, Message: message}:
				return true
			case <-reader.ctx.Done():
				return false
			}
		})
		// A cancelled ctx tears the pipe down from the copy goroutine
		// above, which surfaces here as a read error too; that's a clean
		// shutdown, not a failure worth reporting, so it's the only case
		// deliberately not sent to errCh.
		if err != nil && reader.ctx.Err() == nil {
			select {
			case errCh <- fmt.Errorf("docker: scan %s logs for %s: %w", stream, containerID, err):
			default: // the other stream's scan goroutine already reported one
			}
		}
	}
	go scan("stdout", stdoutR)
	go scan("stderr", stderrR)

	go func() {
		wg.Wait()
		if reader.timedOut() && ctx.Err() == nil {
			select {
			case errCh <- fmt.Errorf("docker: logs %s: %w", containerID, ErrLogReadTimeout):
			default:
			}
		}
		unhook()
		_ = reader.Close()
		close(out)
		close(errCh)
	}()

	return out, errCh
}

const truncatedMark = " [truncated]"

// readLines emits each line of r until emit returns false, cutting one longer than maxLine.
func readLines(r io.Reader, maxLine int, emit func(line string, truncated bool) bool) error {
	br := bufio.NewReaderSize(r, 64*1024)
	var line []byte
	truncated := false
	for {
		chunk, err := br.ReadSlice('\n')
		if err == nil {
			chunk = chunk[:len(chunk)-1]
		}
		if room := maxLine - len(line); len(chunk) > room {
			chunk, truncated = chunk[:room], true
		}
		line = append(line, chunk...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if (err == nil || len(line) > 0) && !emit(strings.TrimSuffix(string(line), "\r"), truncated) {
			return nil
		}
		line, truncated = line[:0], false
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// parseLogLine splits one line of Docker's log output requested with
// Timestamps: true into its RFC3339Nano timestamp prefix and the message
// that follows it. Docker's own format is "<timestamp> <message>" with
// exactly one space as the separator between the two; a line that
// doesn't parse as that shape (or whose prefix isn't a valid timestamp)
// is returned as-is with a zero Timestamp, for the caller to fall back
// to its own clock rather than treating a parse failure as fatal.
func parseLogLine(raw string) (ts time.Time, message string) {
	idx := strings.IndexByte(raw, ' ')
	if idx < 0 {
		return time.Time{}, raw
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw[:idx])
	if err != nil {
		return time.Time{}, raw
	}
	return parsed, raw[idx+1:]
}
