package unsaveddata

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
)

var (
	// ErrSpecialFile means the folder holds a device or pipe, which a volume copy cannot carry.
	ErrSpecialFile = errors.New("the folder holds a device or a named pipe, which cannot be copied")
	// ErrCopyDiffers means the copy does not hold exactly what the container holds.
	ErrCopyDiffers = errors.New("the copy does not match the files in the container")
)

// Sum describes a folder's contents. Digest does not depend on the order of the archive's entries.
type Sum struct {
	Files  int64
	Bytes  int64
	Digest [sha256.Size]byte
}

// Equal reports whether both sums describe the same names, contents, owners and modes.
func (s Sum) Equal(o Sum) bool { return s == o }

// String is the short form for messages.
func (s Sum) String() string {
	// ref: c5586421fd2e
	return fmt.Sprintf("%d files, %d bytes, %s", s.Files, s.Bytes, hex.EncodeToString(s.Digest[:6]))
}

// summer adds one entry at a time. Hard links count as a file with their target's
// contents, because two archivers may pick a different name as the first one.
type summer struct {
	sum      Sum
	contents map[string]content
}

type content struct {
	size int64
	hash [sha256.Size]byte
}

func (s *summer) add(hdr *tar.Header, name string, body io.Reader) error {
	kind, link := "file", ""
	var c content
	switch hdr.Typeflag {
	case tar.TypeReg:
		h := sha256.New()
		n, err := io.Copy(h, body)
		if err != nil {
			return fmt.Errorf("read %q: %w", name, err)
		}
		c.size = n
		h.Sum(c.hash[:0])
		s.contents[name] = c
	case tar.TypeLink:
		target, ok := s.contents[path.Clean(hdr.Linkname)]
		if !ok {
			return fmt.Errorf("%w: %q is a hard link to a file that is not in the folder", ErrCopyDiffers, name)
		}
		c = target
		s.contents[name] = c
	case tar.TypeDir:
		kind = "dir"
	case tar.TypeSymlink:
		kind, link = "link", hdr.Linkname
	default:
		return fmt.Errorf("%w: %q", ErrSpecialFile, name)
	}
	mode := keptMode(hdr)
	if kind == "link" {
		mode = 0
	}
	line := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%d\x00%o\x00%d\x00%d\x00%x", kind, name, link, c.size, mode, hdr.Uid, hdr.Gid, c.hash))
	for i := range s.sum.Digest {
		s.sum.Digest[i] ^= line[i]
	}
	if kind == "file" {
		s.sum.Files++
		s.sum.Bytes += c.size
	}
	return nil
}

// keptMode is the mode a copy keeps: a volume import drops setuid and setgid, except setgid on
// folders, which decides the group of new files.
func keptMode(hdr *tar.Header) int64 {
	if hdr.Typeflag == tar.TypeDir {
		return hdr.Mode & 0o3777
	}
	return hdr.Mode & 0o1777
}

// relative turns "content/images/a.png" into "images/a.png" and the folder itself into ".".
func relative(name, base string) (string, error) {
	name = path.Clean(name)
	if name == base {
		return ".", nil
	}
	rel, ok := strings.CutPrefix(name, base+"/")
	if !ok {
		return "", fmt.Errorf("unexpected entry %q in the copy of %q", name, base)
	}
	return rel, nil
}

// Repack reads the container's tar of folder and writes it to dst as the tar.gz a volume import
// takes, with names relative to the folder. It returns the sum of what it read.
func Repack(ctx context.Context, dst io.Writer, src io.Reader, folder string) (Sum, error) {
	base := path.Base(path.Clean(folder))
	zw, err := gzip.NewWriterLevel(dst, gzip.BestSpeed)
	if err != nil {
		return Sum{}, fmt.Errorf("start copy: %w", err)
	}
	tw := tar.NewWriter(zw)
	s := &summer{contents: map[string]content{}}
	err = eachEntry(ctx, src, func(hdr *tar.Header, body io.Reader) error {
		name, err := relative(hdr.Name, base)
		if err != nil {
			return err
		}
		out := tar.Header{
			Typeflag: hdr.Typeflag, Name: name, Linkname: hdr.Linkname, Size: hdr.Size, Mode: keptMode(hdr),
			Uid: hdr.Uid, Gid: hdr.Gid, ModTime: hdr.ModTime, Format: tar.FormatPAX,
		}
		if hdr.Typeflag == tar.TypeLink {
			if out.Linkname, err = relative(hdr.Linkname, base); err != nil {
				return err
			}
		}
		switch hdr.Typeflag {
		case tar.TypeReg, tar.TypeDir, tar.TypeSymlink, tar.TypeLink:
		default:
			return fmt.Errorf("%w: %q", ErrSpecialFile, name)
		}
		if err := tw.WriteHeader(&out); err != nil {
			return fmt.Errorf("copy %q: %w", name, err)
		}
		return s.add(&out, name, io.TeeReader(body, tw))
	})
	if err != nil {
		return Sum{}, err
	}
	if err := tw.Close(); err != nil {
		return Sum{}, fmt.Errorf("finish copy: %w", err)
	}
	if err := zw.Close(); err != nil {
		return Sum{}, fmt.Errorf("finish copy: %w", err)
	}
	return s.sum, nil
}

// SumArchive reads a volume export (tar.gz with names below ".") and sums it.
func SumArchive(ctx context.Context, src io.Reader) (Sum, error) {
	zr, err := gzip.NewReader(src)
	if err != nil {
		return Sum{}, fmt.Errorf("read the copy back: %w", err)
	}
	defer func() { _ = zr.Close() }()
	s := &summer{contents: map[string]content{}}
	err = eachEntry(ctx, zr, func(hdr *tar.Header, body io.Reader) error {
		return s.add(hdr, path.Clean(hdr.Name), body)
	})
	return s.sum, err
}

// List reads the container's tar of folder and returns its regular files with absolute paths.
// It stops without an error at maxBytes of file contents or at the context's end.
func List(ctx context.Context, src io.Reader, folder string, maxBytes int64) (VolumeListing, error) {
	base := path.Base(path.Clean(folder))
	var out VolumeListing
	var seen int64
	err := eachEntry(ctx, src, func(hdr *tar.Header, _ io.Reader) error {
		switch hdr.Typeflag {
		case tar.TypeReg:
		case tar.TypeDir, tar.TypeSymlink, tar.TypeLink:
			return nil
		default:
			out.Special++
			return nil
		}
		rel, err := relative(hdr.Name, base)
		if err != nil {
			return err
		}
		out.Files = append(out.Files, File{Path: path.Join(folder, rel), Size: hdr.Size, ModTime: hdr.ModTime})
		if seen += hdr.Size; maxBytes > 0 && seen > maxBytes {
			return errStop
		}
		return nil
	})
	switch {
	case err == nil:
		out.Complete = true
		return out, nil
	case errors.Is(err, errStop), errors.Is(err, context.DeadlineExceeded):
		return out, nil
	default:
		return VolumeListing{}, err
	}
}

// Size totals a listing.
func (l VolumeListing) Size() (files int, bytes int64, last time.Time) {
	for _, f := range l.Files {
		files++
		bytes += f.Size
		if f.ModTime.After(last) {
			last = f.ModTime
		}
	}
	return files, bytes, last
}

var errStop = errors.New("stop")

func eachEntry(ctx context.Context, src io.Reader, fn func(*tar.Header, io.Reader) error) error {
	tr := tar.NewReader(src)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("read files: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if err := fn(hdr, tr); err != nil {
			return err
		}
	}
}
