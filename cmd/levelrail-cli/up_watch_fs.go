package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/sourceupload"
)

// treeFingerprint hashes path, size, mode and modification time of every file an upload would send,
// so ignored files never trigger a deploy.
func treeFingerprint(ctx context.Context, dir string, maxBytes int64) (string, error) {
	// ref: d59688b9dc11
	plan, err := sourceupload.Scan(ctx, dir, sourceupload.Options{MaxBytes: maxBytes})
	if err != nil {
		return "", fmt.Errorf("scan %q: %w", dir, err)
	}
	h := sha256.New()
	for _, f := range plan.Files {
		st, err := os.Lstat(filepath.Join(plan.Root, filepath.FromSlash(f.Path)))
		if err != nil {
			// Editors replace files while saving; the next poll sees the settled tree.
			return "", fmt.Errorf("stat %q: %w", f.Path, err)
		}
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00%o\x00%d\n", f.Path, st.Size(), st.Mode().Perm(), st.ModTime().UnixNano())
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// treeWatcher polls a directory and reports when it differs from what was last deployed and has stopped changing.
type treeWatcher struct {
	fingerprint func(context.Context) (string, error)
	sleep       func(context.Context, time.Duration) error
	poll        time.Duration
	debounce    time.Duration
	warn        io.Writer
}

// next blocks until the tree differs from deployed and stays the same for the debounce window,
// then returns its fingerprint. Saves made while waiting replace each other, so only the latest is deployed.
func (w treeWatcher) next(ctx context.Context, deployed string) (string, error) {
	var last string
	var quiet time.Duration
	var lastErr string
	for {
		if err := w.sleep(ctx, w.poll); err != nil {
			return "", err
		}
		cur, err := w.fingerprint(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if msg := err.Error(); msg != lastErr {
				_, _ = fmt.Fprintf(w.warn, "watch: %s\n", msg)
				lastErr = msg
			}
			last, quiet = "", 0
			continue
		}
		lastErr = ""
		if cur == deployed {
			last, quiet = "", 0
			continue
		}
		if cur != last {
			last, quiet = cur, 0
		} else {
			quiet += w.poll
		}
		if quiet >= w.debounce {
			return cur, nil
		}
	}
}
