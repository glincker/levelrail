package pipeline

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

// buildFiles lists the workspace paths a build step adds to its source,
// from with.files (one per line, or comma separated).
func buildFiles(v string) ([]string, error) {
	var raw []string
	for _, p := range strings.FieldsFunc(v, func(r rune) bool { return r == '\n' || r == ',' }) {
		if p = strings.TrimSpace(p); p != "" {
			raw = append(raw, p)
		}
	}
	if len(raw) == 0 {
		return nil, errors.New("build with.files lists no path")
	}
	paths, err := cleanArtifactPaths(raw)
	if err != nil {
		return nil, fmt.Errorf("build with.files: %w", err)
	}
	for _, p := range paths {
		if isGitDirPath(p) {
			return nil, fmt.Errorf("build with.files: %q is git metadata and cannot be replaced", p)
		}
	}
	return paths, nil
}

func isGitDirPath(p string) bool {
	top, _, _ := strings.Cut(p, "/")
	return strings.EqualFold(top, ".git")
}

// buildFileAdder returns the function that copies the step's workspace files over
// a fresh clone, or nil when the step names none.
func (jr *jobRun) buildFileAdder(k int, step Step) (func(ctx context.Context, dir string) error, error) {
	if step.With["files"] == "" {
		return nil, nil
	}
	paths, err := buildFiles(step.With["files"])
	if err != nil {
		return nil, err
	}
	if jr.e.cfg.Artifacts == nil {
		return nil, errors.New("build with.files needs artifact storage, which is not configured on this control plane")
	}
	lim := jr.e.cfg.Artifacts.Limits()
	return func(ctx context.Context, dir string) error {
		cid, err := jr.ensureContainer(ctx)
		if err != nil {
			return err
		}
		pl := packLimits{MaxUnpacked: lim.MaxUnpackedBytes, MaxEntries: lim.MaxEntries, Secrets: jr.mask.values()}
		pr, pw := io.Pipe()
		packed := make(chan error, 1)
		go func() {
			tw := tar.NewWriter(pw)
			err := jr.packTar(ctx, cid, paths, tw, pl)
			if err == nil {
				err = tw.Close()
			}
			_ = pw.CloseWithError(err)
			packed <- err
		}()
		n, xerr := extractOver(dir, pr)
		_ = pr.CloseWithError(errStopPacking)
		perr := <-packed
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// The packing error is the cause when both sides failed, unless extraction stopped it.
		if perr != nil && !errors.Is(perr, errStopPacking) {
			return fmt.Errorf("add workspace files to the build: %w", perr)
		}
		if xerr != nil {
			return fmt.Errorf("add workspace files to the build: %w", xerr)
		}
		jr.sink.Line(k, "stdout", fmt.Sprintf("added %d files from the workspace (%s)", n, strings.Join(paths, ", ")))
		return nil
	}, nil
}

var errStopPacking = errors.New("extraction stopped")

// extractOver unpacks a packed tar into dir, replacing files of the same name, and
// returns how many files it wrote. Nothing is written through a symlink, so
// neither the repository nor the workspace can redirect a write.
func extractOver(dir string, src io.Reader) (int, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, fmt.Errorf("open build directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	written := map[string]bool{}
	tr := tar.NewReader(src)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return len(written), nil
		}
		if err != nil {
			return len(written), err
		}
		name := path.Clean(h.Name)
		if isGitDirPath(name) {
			return len(written), fmt.Errorf("%q is git metadata and cannot be replaced", name)
		}
		if err := extractEntry(root, name, h, tr, written); err != nil {
			return len(written), err
		}
	}
}

func extractEntry(root *os.Root, name string, h *tar.Header, body io.Reader, written map[string]bool) error {
	if h.Typeflag == tar.TypeDir {
		return ensureRealDir(root, name)
	}
	if err := ensureRealDir(root, path.Dir(name)); err != nil {
		return err
	}
	if h.Typeflag == tar.TypeLink && (!written[path.Clean(h.Linkname)] || path.Clean(h.Linkname) == name) {
		return fmt.Errorf("hard link %q points at a file that was not copied", name)
	}
	if st, err := root.Lstat(name); err == nil {
		if st.IsDir() {
			return fmt.Errorf("%q is a directory in the repository and a file in the workspace", name)
		}
		if err := root.Remove(name); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	switch h.Typeflag {
	case tar.TypeReg:
		// Owner read is needed to send the file to the builder.
		mode := os.FileMode(h.Mode&0o777) | 0o600 //nolint:gosec // masked to permission bits
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, body) //nolint:gosec // the packer already capped the unpacked size
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("write %q: %w", name, err)
		}
	case tar.TypeSymlink:
		if err := root.Symlink(h.Linkname, name); err != nil {
			return err
		}
	case tar.TypeLink:
		if err := root.Link(path.Clean(h.Linkname), name); err != nil {
			return err
		}
	default:
		return fmt.Errorf("%q has an unsupported type", name)
	}
	written[name] = true
	return nil
}

// ensureRealDir creates dir and its parents, refusing any part that exists as
// something other than a real directory.
func ensureRealDir(root *os.Root, dir string) error {
	if dir == "." {
		return nil
	}
	cur := ""
	for part := range strings.SplitSeq(dir, "/") {
		cur = path.Join(cur, part)
		st, err := root.Lstat(cur)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := root.Mkdir(cur, 0o755); err != nil {
				return err
			}
		case err != nil:
			return err
		case !st.IsDir():
			return fmt.Errorf("%q is a file or symlink in the repository, so nothing can be copied under it", cur)
		}
	}
	return nil
}
