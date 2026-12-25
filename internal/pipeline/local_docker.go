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
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/glincker/levelrail/internal/docker"
)

// LocalSessionLabel marks every container and volume of one local run.
const LocalSessionLabel = "run-local.session"

// LocalDocker is the local daemon surface a local run uses. *docker.Client satisfies it.
type LocalDocker interface {
	Runtime
	ServiceRuntime
	EnsureOwnedVolume(ctx context.Context, name string, owner docker.VolumeOwner) error
	RemoveVolume(ctx context.Context, name string) error
}

// runtime copies the working tree into each job container and remembers
// what it created so all of it can be removed.
type localRuntime struct {
	LocalDocker
	session  string
	jobLabel string
	// copyTree fills a started job container's workspace; jobKey selects the job.
	copyTree func(ctx context.Context, containerID, jobKey string) error

	mu      sync.Mutex
	pending map[string]string
	volumes map[string]bool
}

func newLocalRuntime(d LocalDocker, session string) *localRuntime {
	// ref: f2085a982181
	return &localRuntime{LocalDocker: d, session: session, jobLabel: session + ".pipeline.job", pending: map[string]string{}, volumes: map[string]bool{}}
}

func (r *localRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	if spec.Network != nil && spec.Network.Name == "host" {
		return "", errors.New("run-local never uses the host network")
	}
	labels := map[string]string{LocalSessionLabel: r.session}
	for k, v := range spec.Labels {
		labels[k] = v
	}
	spec.Labels = labels
	id, err := r.LocalDocker.Create(ctx, spec)
	if key := spec.Labels[r.jobLabel]; err == nil && key != "" && spec.Labels[r.session+".pipeline.service"] == "" {
		r.mu.Lock()
		r.pending[id] = key
		r.mu.Unlock()
	}
	return id, err
}

func (r *localRuntime) Start(ctx context.Context, id string) error {
	if err := r.LocalDocker.Start(ctx, id); err != nil {
		return err
	}
	r.mu.Lock()
	key := r.pending[id]
	delete(r.pending, id)
	r.mu.Unlock()
	if key == "" || r.copyTree == nil {
		return nil
	}
	if err := r.copyTree(ctx, id, key); err != nil {
		return fmt.Errorf("copy the working tree into the job: %w", err)
	}
	return nil
}

// Remove also deletes the anonymous volumes an image declares.
func (r *localRuntime) Remove(ctx context.Context, id string, force bool) error {
	return r.RemoveWithVolumes(ctx, id, force)
}

func (r *localRuntime) EnsureVolume(ctx context.Context, name string) error {
	r.mu.Lock()
	r.volumes[name] = true
	r.mu.Unlock()
	return r.EnsureOwnedVolume(ctx, name, docker.VolumeOwner{App: "run-local", Name: r.session})
}

// sweep removes whatever of this session still exists and reports what it could not.
func (r *localRuntime) sweep(ctx context.Context) error {
	var errs []error
	containers, err := r.ListByPrefix(ctx, r.session+"-")
	errs = append(errs, err)
	for _, c := range containers {
		errs = append(errs, r.RemoveWithVolumes(ctx, c.ID, true))
	}
	networks, err := r.ListNetworksByPrefix(ctx, r.session+"-")
	errs = append(errs, err)
	for _, n := range networks {
		errs = append(errs, r.RemoveNetwork(ctx, n.Name))
	}
	r.mu.Lock()
	names := make([]string, 0, len(r.volumes))
	for n := range r.volumes {
		names = append(names, n)
	}
	r.mu.Unlock()
	sort.Strings(names)
	for _, n := range names {
		// The engine removes most volumes itself, so a missing one is fine.
		if err := r.RemoveVolume(ctx, n); err != nil && !strings.Contains(strings.ToLower(err.Error()), "no such volume") {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// LocalTree selects what of the working tree is copied.
type LocalTree struct {
	Root     string
	Exclude  []string
	EnvFiles bool
	// Skip holds absolute paths that are never copied, such as the secrets file.
	Skip []string
}

func (o LocalTree) excluded(rel, abs string) bool {
	base := path.Base(rel)
	if slices.Contains(o.Skip, abs) {
		return true
	}
	if !o.EnvFiles && (base == ".env" || strings.HasPrefix(base, ".env.")) {
		if !strings.HasSuffix(base, ".example") && !strings.HasSuffix(base, ".sample") && !strings.HasSuffix(base, ".template") {
			return true
		}
	}
	for _, p := range o.Exclude {
		if ok, _ := path.Match(p, rel); ok {
			return true
		}
		if ok, _ := path.Match(p, base); ok {
			return true
		}
	}
	return false
}

// writeLocalTree streams the working tree as a tar. Links are stored as links, and
// modes are opened up so a non-root job image can write to its scratch copy.
func writeLocalTree(ctx context.Context, w io.Writer, o LocalTree) error {
	tw := tar.NewWriter(w)
	root, err := os.OpenRoot(o.Root)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	err = filepath.WalkDir(o.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == o.Root {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(o.Root, p)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if o.excluded(slash, p) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h := &tar.Header{Name: slash, Mode: int64(info.Mode().Perm()), ModTime: info.ModTime()}
		switch {
		case d.IsDir():
			h.Typeflag, h.Name, h.Mode = tar.TypeDir, slash+"/", h.Mode|0o777
		case info.Mode()&fs.ModeSymlink != 0:
			h.Typeflag = tar.TypeSymlink
			if h.Linkname, err = os.Readlink(p); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			h.Typeflag, h.Size, h.Mode = tar.TypeReg, info.Size(), h.Mode|0o666
			// Windows keeps no executable bit, so a step could not run a checked out script.
			if runtime.GOOS == "windows" {
				h.Mode |= 0o111
			}
		default:
			return nil
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return nil
		}
		f, err := root.Open(rel)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		_, err = io.CopyN(tw, f, h.Size)
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

func copyLocalTree(ctx context.Context, rt Runtime, containerID string, o LocalTree, maxBytes int64) error {
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := writeLocalTree(ctx, pw, o)
		_ = pw.CloseWithError(err)
		done <- err
	}()
	err := rt.CopyToContainer(ctx, containerID, "/workspace", pr, maxBytes)
	_ = pr.Close()
	walkErr := <-done
	if errors.Is(err, docker.ErrArchiveTooLarge) {
		return fmt.Errorf("the working tree is larger than %d bytes: use --exclude or raise %s", maxBytes, EnvLocalMaxWorkspace)
	}
	if err != nil {
		return err
	}
	return walkErr
}
