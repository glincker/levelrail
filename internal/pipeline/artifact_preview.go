package pipeline

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"unicode/utf8"
)

var (
	// ErrArtifactFileNotFound means the archive holds no regular file at that path.
	ErrArtifactFileNotFound = errors.New("pipeline: no such file in the artifact")
	// ErrArtifactNotPreviewable means the file is neither text nor a supported image.
	ErrArtifactNotPreviewable = errors.New("pipeline: file is not text or a supported image")
	// ErrArtifactPreviewTooLarge means an image is over the preview limit; it cannot be cut like text.
	ErrArtifactPreviewTooLarge = errors.New("pipeline: image is over the preview limit")
)

// Preview kinds.
const (
	ArtifactPreviewText  = "text"
	ArtifactPreviewImage = "image"
)

// ArtifactFile is one regular file inside a stored archive.
type ArtifactFile struct {
	Path string
	Size int64
}

// ArtifactPreview is a bounded read of one file. ContentType is decided by
// this package, never by the archive.
type ArtifactPreview struct {
	ArtifactFile
	Kind        string
	ContentType string
	Truncated   bool
	Data        []byte
}

// ListArtifactFiles names at most limit regular files of a gzip tar, and
// reports whether more were left out.
func ListArtifactFiles(ctx context.Context, archive io.Reader, limit int) (files []ArtifactFile, truncated bool, err error) {
	// ref: 29868345a2c5
	files = []ArtifactFile{}
	err = walkArtifact(ctx, archive, func(f ArtifactFile, _ io.Reader) (bool, error) {
		if len(files) >= limit {
			truncated = true
			return true, nil
		}
		files = append(files, f)
		return false, nil
	})
	return files, truncated, err
}

// PreviewArtifactFile reads one file of a gzip tar. Text is cut at maxBytes, an
// image over it is refused, and anything else is ErrArtifactNotPreviewable.
func PreviewArtifactFile(ctx context.Context, archive io.Reader, name string, maxBytes int64) (ArtifactPreview, error) {
	var out ArtifactPreview
	found := false
	err := walkArtifact(ctx, archive, func(f ArtifactFile, body io.Reader) (bool, error) {
		if f.Path != name {
			return false, nil
		}
		found = true
		data, err := io.ReadAll(io.LimitReader(body, maxBytes))
		if err != nil {
			return true, fmt.Errorf("pipeline: read artifact file: %w", err)
		}
		out, err = classifyPreview(f, data)
		return true, err
	})
	if err != nil {
		return ArtifactPreview{}, err
	}
	if !found {
		return ArtifactPreview{}, ErrArtifactFileNotFound
	}
	return out, nil
}

// classifyPreview trusts only the bytes. HTML and SVG are text here, so a
// viewer shows their source and never a document that can run script.
func classifyPreview(f ArtifactFile, data []byte) (ArtifactPreview, error) {
	p := ArtifactPreview{ArtifactFile: f, Data: data, Truncated: int64(len(data)) < f.Size}
	switch ct := http.DetectContentType(data); ct {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		if p.Truncated {
			return ArtifactPreview{}, ErrArtifactPreviewTooLarge
		}
		p.Kind, p.ContentType = ArtifactPreviewImage, ct
		return p, nil
	}
	if p.Truncated {
		p.Data = trimPartialRune(data)
	}
	if !isPlainText(p.Data) {
		return ArtifactPreview{}, ErrArtifactNotPreviewable
	}
	p.Kind, p.ContentType = ArtifactPreviewText, "text/plain; charset=utf-8"
	return p, nil
}

func isPlainText(b []byte) bool {
	for _, c := range b {
		if c == 0 {
			return false
		}
	}
	return utf8.Valid(b)
}

// trimPartialRune drops a multi-byte rune that the size cap cut in half.
func trimPartialRune(b []byte) []byte {
	for i := len(b) - 1; i >= 0 && i >= len(b)-utf8.UTFMax; i-- {
		if utf8.RuneStart(b[i]) {
			if !utf8.FullRune(b[i:]) {
				return b[:i]
			}
			break
		}
	}
	return b
}

func walkArtifact(ctx context.Context, archive io.Reader, visit func(ArtifactFile, io.Reader) (stop bool, err error)) error {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return fmt.Errorf("pipeline: read artifact archive: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(ctxReader{ctx: ctx, r: gz})
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("pipeline: read artifact archive: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		stop, err := visit(ArtifactFile{Path: path.Clean(h.Name), Size: h.Size}, tr)
		if stop || err != nil {
			return err
		}
	}
}

// ctxReader stops a long unpack once the viewer has gone away.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
