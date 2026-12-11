package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

const safetyMountPath = "/safety"

const wipeVolumeScript = "cd " + volumeMountPath + " && rm -rf -- ..?* .[!.]* *"

type volumeRemover interface {
	RemoveVolume(ctx context.Context, name string) error
}

type skipSafetyKey struct{}

// WithoutSafetyCopy makes restores under ctx overwrite a volume without keeping its old files to fall back on.
func WithoutSafetyCopy(ctx context.Context) context.Context {
	// ref: 7b5cb2c3aef1
	return context.WithValue(ctx, skipSafetyKey{}, true)
}

// safetyCopy is a volume's previous contents, held in a scratch volume while a restore runs.
type safetyCopy struct {
	rt     docker.Runtime
	id     string
	volume string
	keep   bool
}

func takeSafetyCopy(ctx context.Context, rt docker.Runtime, volumeName string) (*safetyCopy, error) {
	suffix, err := randomHelperSuffix()
	if err != nil {
		return nil, fmt.Errorf("generate safety copy name: %w", err)
	}
	c := &safetyCopy{rt: rt, volume: volumeName + "-safety-" + suffix}
	spec := docker.ContainerSpec{
		Name:    "volsafety-" + suffix,
		Image:   volumeHelperImage,
		Command: []string{"sleep", "86400"},
		Volumes: []docker.VolumeMount{
			{Name: volumeName, ContainerPath: volumeMountPath},
			{Name: c.volume, ContainerPath: safetyMountPath},
		},
	}
	if c.id, err = rt.Create(ctx, spec); err != nil {
		c.remove()
		return nil, fmt.Errorf("create safety copy helper: %w", err)
	}
	if err = rt.Start(ctx, c.id); err == nil {
		_, err = helperOutput(ctx, rt, c.id, "cp -a "+volumeMountPath+"/. "+safetyMountPath+"/")
	}
	if err != nil {
		c.remove()
		return nil, err
	}
	return c, nil
}

// rollback puts the previous files back; if that fails the copy is kept for a person.
func (c *safetyCopy) rollback(ctx context.Context) error {
	if _, err := helperOutput(ctx, c.rt, c.id, wipeVolumeScript+" && cp -a "+safetyMountPath+"/. "+volumeMountPath+"/"); err != nil {
		c.keep = true
		return err
	}
	return nil
}

func (c *safetyCopy) remove() {
	ctx := context.Background()
	if c.id != "" {
		_ = c.rt.Remove(ctx, c.id, true)
	}
	if rm, ok := c.rt.(volumeRemover); ok && !c.keep {
		_ = rm.RemoveVolume(ctx, c.volume)
	}
}

func helperOutput(ctx context.Context, rt docker.Runtime, id, script string) (string, error) {
	return (&VolumeTransfer{Runtime: rt}).execOutput(ctx, id, []string{"sh", "-c", script})
}

// archiveTally counts the files in a restore stream as it passes, to compare with what landed.
type archiveTally struct {
	src     io.Reader
	pw      *io.PipeWriter
	done    chan struct{}
	files   int64
	bytes   int64
	valid   bool
	readErr error
}

func newArchiveTally(src io.Reader) *archiveTally {
	pr, pw := io.Pipe()
	t := &archiveTally{src: src, pw: pw, done: make(chan struct{})}
	go t.count(pr)
	return t
}

// Read implements io.Reader and remembers a source failure the extractor may not report.
func (t *archiveTally) Read(p []byte) (int, error) {
	n, err := t.src.Read(p)
	if n > 0 {
		_, _ = t.pw.Write(p[:n])
	}
	if err != nil && !errors.Is(err, io.EOF) {
		t.readErr = err
	}
	return n, err
}

func (t *archiveTally) count(pr *io.PipeReader) {
	defer close(t.done)
	defer func() { _, _ = io.Copy(io.Discard, pr) }()
	sizes := map[string]int64{}
	tr := tar.NewReader(pr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			t.valid = true
			break
		}
		if err != nil {
			return
		}
		switch hdr.Typeflag {
		case tar.TypeReg:
			sizes[path.Clean(hdr.Name)] = hdr.Size
		case tar.TypeLink:
			sizes[path.Clean(hdr.Name)] = sizes[path.Clean(hdr.Linkname)]
		}
	}
	for _, size := range sizes {
		t.files++
		t.bytes += size
	}
}

// finish ends the count; safe to call more than once.
func (t *archiveTally) finish() {
	_ = t.pw.Close()
	<-t.done
}

// verifyRestored compares the volume with the archive; an empty or unreadable archive listing is left to tar.
func verifyRestored(ctx context.Context, rt docker.Runtime, id string, t *archiveTally) error {
	if !t.valid || t.files == 0 {
		return nil
	}
	out, err := helperOutput(ctx, rt, id, "find "+volumeMountPath+" -type f -exec stat -c %s {} + | awk '{n++; s+=$1} END {printf \"%d %.0f\", n, s}'")
	if err != nil {
		return fmt.Errorf("verify restored files: %w", err)
	}
	if want := fmt.Sprintf("%d %d", t.files, t.bytes); strings.TrimSpace(out) != want {
		return fmt.Errorf("restored files do not match the backup: expected %q (files bytes), found %q", want, strings.TrimSpace(out))
	}
	return nil
}
