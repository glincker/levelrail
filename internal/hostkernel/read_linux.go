//go:build linux

package hostkernel

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// maxRecords and recordBytes bound one pass over the ring buffer.
const (
	maxRecords  = 50000
	recordBytes = 8192
)

// Read reports the faults in the kernel ring buffer since since.
func Read(since time.Time) Report {
	// ref: 445741604778
	out := Report{Since: since, Events: []Event{}}
	records, err := readKmsg()
	if err != nil {
		out.Reason = "the kernel log cannot be read: " + err.Error()
		return out
	}
	out.Available = true
	out.Events = Parse(records, since)
	return out
}

func readKmsg() ([]Record, error) {
	boot, err := bootTime()
	if err != nil {
		return nil, err
	}
	// A raw descriptor: non blocking reads must end with EAGAIN, not park in the Go poller.
	fd, err := syscall.Open("/dev/kmsg", syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/kmsg: %w", err)
	}
	defer func() { _ = syscall.Close(fd) }()
	buf := make([]byte, recordBytes)
	var out []Record
	for range maxRecords {
		n, err := syscall.Read(fd, buf)
		switch {
		case errors.Is(err, syscall.EPIPE), errors.Is(err, syscall.EINTR): // overwritten while reading
			continue
		case errors.Is(err, syscall.EAGAIN):
			return out, nil
		case err != nil:
			return nil, fmt.Errorf("read /dev/kmsg: %w", err)
		case n == 0:
			return out, nil
		}
		if r, ok := parseKmsg(string(buf[:n]), boot); ok {
			out = append(out, r)
		}
	}
	return out, nil
}

func bootTime() (time.Time, error) {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return time.Time{}, fmt.Errorf("read uptime: %w", err)
	}
	first, _, _ := strings.Cut(string(raw), " ")
	secs, err := strconv.ParseFloat(first, 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse uptime: %w", err)
	}
	return time.Now().Add(-time.Duration(secs * float64(time.Second))), nil
}
