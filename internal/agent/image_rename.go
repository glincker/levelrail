package agent

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"
)

// maxArchiveNames bounds the small files of an image archive that name its tags.
const maxArchiveNames = 8 << 20

// renamedArchive streams a docker save archive of one tag as if it had been saved under another tag of the same repository.
type renamedArchive struct {
	*io.PipeReader
	src  io.Closer
	once sync.Once
	err  error
}

func renameArchive(src io.ReadCloser, from, to string) io.ReadCloser {
	// ref: 76e3b651037c
	pr, pw := io.Pipe()
	go func() { _ = pw.CloseWithError(copyRenamed(pw, src, tagOf(from), tagOf(to))) }()
	return &renamedArchive{PipeReader: pr, src: src}
}

// Close also ends a blocked read of the source.
func (r *renamedArchive) Close() error {
	r.once.Do(func() {
		_ = r.PipeReader.Close()
		r.err = r.src.Close()
	})
	return r.err
}

func tagOf(ref string) string { return ref[strings.LastIndex(ref, ":")+1:] }

// copyRenamed only touches the files that name tags; layers and configs are addressed by content and pass through.
func copyRenamed(w io.Writer, r io.Reader, from, to string) error {
	tr, tw := tar.NewReader(r), tar.NewWriter(w)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return tw.Close()
		}
		if err != nil {
			return fmt.Errorf("read the image archive: %w", err)
		}
		var body io.Reader = tr
		switch path.Clean(h.Name) {
		case "manifest.json", "index.json", "repositories":
			if h.Size > maxArchiveNames {
				return fmt.Errorf("%s in the image archive is larger than %d bytes", h.Name, maxArchiveNames)
			}
			raw, err := io.ReadAll(tr)
			if err != nil {
				return fmt.Errorf("read the image archive: %w", err)
			}
			raw = bytes.ReplaceAll(raw, []byte(from), []byte(to))
			h.Size, body = int64(len(raw)), bytes.NewReader(raw)
		}
		if err := tw.WriteHeader(h); err != nil {
			return fmt.Errorf("write the image archive: %w", err)
		}
		if _, err := io.Copy(tw, body); err != nil {
			return fmt.Errorf("write the image archive: %w", err)
		}
	}
}
