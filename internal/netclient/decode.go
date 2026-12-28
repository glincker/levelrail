package netclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

const (
	envMaxBody     = "APP_MAX_OUTBOUND_BODY_BYTES"
	defaultMaxBody = 16 << 20
)

// ErrBodyTooLarge reports an answer bigger than the configured limit.
var ErrBodyTooLarge = errors.New("response body too large, raise " + envMaxBody)

// MaxBody is the size limit for one decoded outbound answer.
func MaxBody() int64 {
	// ref: 390d00f86590
	if n, err := strconv.ParseInt(os.Getenv(envMaxBody), 10, 64); err == nil && n > 0 {
		return n
	}
	return defaultMaxBody
}

type cappedReader struct {
	r    io.Reader
	left int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	// One byte past the limit tells "exactly full" from "too large".
	if int64(len(p)) > c.left+1 {
		p = p[:c.left+1]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return 0, ErrBodyTooLarge
	}
	return n, err
}

// DecodeJSON decodes one JSON value from r, reading at most MaxBody bytes.
func DecodeJSON(r io.Reader, out any) error {
	if err := json.NewDecoder(&cappedReader{r: r, left: MaxBody()}).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}
