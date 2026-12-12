package credbroker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// IngestMaxBytes caps the stdin stream so a runaway writer cannot fill the tmpfs.
const IngestMaxBytes = 1 << 20

// Ingest reads a JSON object of route name to secret value from r and writes each value to dir/<name>.
// The values arrive on stdin and land only in the broker's tmpfs, never in argv, env or an image layer.
func Ingest(r io.Reader, dir string) error {
	if dir == "" {
		return errors.New("credbroker: secret directory is required")
	}
	raw, err := io.ReadAll(io.LimitReader(r, IngestMaxBytes+1))
	if err != nil {
		return fmt.Errorf("credbroker: read secrets: %w", err)
	}
	if len(raw) > IngestMaxBytes {
		return errors.New("credbroker: secret payload too large")
	}
	var secrets map[string]string
	if err := json.Unmarshal(raw, &secrets); err != nil {
		return errors.New("credbroker: secret payload is not a JSON object of strings")
	}
	for n := range secrets {
		if !NameRe.MatchString(n) {
			return fmt.Errorf("credbroker: invalid route name %q", n)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("credbroker: create secret dir: %w", err)
	}
	for n, v := range secrets {
		// Write then rename so a request never reads a half written value.
		tmp := filepath.Join(dir, "."+n+".tmp")
		if err := os.WriteFile(tmp, []byte(v), 0o400); err != nil {
			return fmt.Errorf("credbroker: write secret %q: %w", n, err)
		}
		if err := os.Rename(tmp, filepath.Join(dir, n)); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("credbroker: place secret %q: %w", n, err)
		}
	}
	return nil
}
