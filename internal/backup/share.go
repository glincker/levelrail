package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/sharemount"
	"github.com/glincker/levelrail/internal/store"
)

// ShareEndpointScheme marks a destination on a registered network share.
const ShareEndpointScheme = store.ShareEndpointScheme

const (
	shareVolumePrefix = "lr-share-backup-"
	sharePartSuffix   = ".part"
	shareProbeName    = ".probe"
	shareRemoveWait   = 30 * time.Second
)

var errShareUnavailable = errors.New("backup: network share destinations are not available on this control plane")

// ShareReader reads one registered network share.
type ShareReader interface {
	GetNetworkShare(ctx context.Context, id string) (store.NetworkShare, error)
}

// IsShare reports whether d is a network share destination.
func (d Destination) IsShare() bool { return strings.HasPrefix(d.Endpoint, ShareEndpointScheme) }

// CleanShareFolder validates the optional folder inside a share; empty means its root.
func CleanShareFolder(p string) (string, error) {
	// ref: 80e9ae8d4555
	if strings.Trim(strings.TrimSpace(p), "/") == "" {
		return "", nil
	}
	c, err := CleanLocalPath(p)
	if err != nil || strings.ContainsAny(c, "\n\r'\"\\") {
		return "", errors.New("backup: the folder must be a relative directory inside the share")
	}
	return c, nil
}

type shareMount struct {
	opts     map[string]string
	address  string
	password string
}

// shareTarget resolves d into what to mount and the folder inside it.
func (s *Restic) shareTarget(ctx context.Context, d Destination) (*shareMount, string, error) {
	if s.Shares == nil {
		return nil, "", errShareUnavailable
	}
	folder, err := CleanShareFolder(d.Bucket)
	if err != nil {
		return nil, "", err
	}
	share, err := s.Shares.GetNetworkShare(ctx, strings.TrimPrefix(d.Endpoint, ShareEndpointScheme))
	if err != nil {
		return nil, "", fmt.Errorf("backup: network share for this destination: %w", err)
	}
	password := ""
	if share.Protocol == store.NetworkShareProtocolCIFS {
		password, err = s.Secrets.Resolve(ctx, store.NetworkShareSecretsKey(share.ID), "password")
		if err != nil {
			return nil, "", fmt.Errorf("backup: password for share %q: %w", share.Name, err)
		}
	}
	opts, err := docker.NetworkShareDriverOpts(docker.NetworkShareVolumeOpts{
		Protocol: share.Protocol, Host: share.Host, RemotePath: share.RemotePath,
		MountOptions: share.MountOptions, Username: share.Username, Password: password,
	})
	if err != nil {
		return nil, "", fmt.Errorf("backup: share %q: %w", share.Name, err)
	}
	return &shareMount{opts: opts, address: sharemount.Address(share), password: password}, folder, nil
}

// mount creates a volume for this run on rt's node; release removes it.
func (m *shareMount) mount(ctx context.Context, rt docker.Runtime) (string, func(), error) {
	ensurer, ok := rt.(docker.ShareVolumeEnsurer)
	remover, canRemove := rt.(docker.VolumeRemover)
	if !ok || !canRemove {
		return "", nil, errors.New("backup: this node cannot mount network shares")
	}
	suffix, err := randomSuffix()
	if err != nil {
		return "", nil, err
	}
	name := shareVolumePrefix + suffix
	if err := ensurer.EnsureShareVolume(ctx, docker.ShareVolume{Name: name, DriverOpts: m.opts, Address: m.address}); err != nil {
		return "", nil, fmt.Errorf("backup: mount share: %s", docker.RedactMountSecrets(err.Error()))
	}
	return name, func() {
		rmCtx, cancel := context.WithTimeout(context.Background(), shareRemoveWait)
		defer cancel()
		_ = remover.RemoveVolume(rmCtx, name)
	}, nil
}

func randomSuffix() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("backup: helper name: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// shareSession is a short lived helper with the share mounted, for stored (non snapshot) objects.
type shareSession struct {
	*resticSession
	root string
}

func (r Routed) openShare(ctx context.Context, d Destination) (*shareSession, error) {
	s := r.Restic
	if s == nil || s.Runtime == nil {
		return nil, errShareUnavailable
	}
	mount, folder, err := s.shareTarget(ctx, d)
	if err != nil {
		return nil, err
	}
	sess, err := s.start(ctx, s.Runtime, resticConfig{share: mount, redact: []string{mount.password}}, "")
	if err != nil {
		return nil, err
	}
	return &shareSession{resticSession: sess, root: path.Join(resticLocalRepo, folder)}, nil
}

func (s *shareSession) path(key string) (string, error) {
	full := path.Join(s.root, key)
	if key == "" || !strings.HasPrefix(full, s.root+"/") {
		return "", fmt.Errorf("backup: object key %q leaves the destination", key)
	}
	return full, nil
}

// sourceCounter records what ExecWithInput really read, since it drops copy errors.
type sourceCounter struct {
	r      io.Reader
	n      atomic.Int64
	failed atomic.Pointer[error]
}

func (c *sourceCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	if err != nil && !errors.Is(err, io.EOF) {
		c.failed.Store(&err)
	}
	return n, err
}

func (s *shareSession) put(ctx context.Context, key string, rd io.Reader) error {
	dst, err := s.path(key)
	if err != nil {
		return err
	}
	suffix, err := randomSuffix()
	if err != nil {
		return err
	}
	tmp := dst + "." + suffix + sharePartSuffix
	// A cut off stream must not leave a short object under the real name.
	defer func() {
		_, _ = s.exec(context.WithoutCancel(ctx), []string{"rm", "-f", "--", tmp})
	}()
	src := &sourceCounter{r: rd}
	out, err := s.rt.ExecWithInput(ctx, s.id, []string{"sh", "-c", `mkdir -p -- "$(dirname -- "$1")" && cat > "$1"`, "sh", tmp}, src)
	if err != nil {
		return s.clean(err)
	}
	_, err = io.Copy(io.Discard, out)
	_ = out.Close()
	if err != nil {
		return s.clean(err)
	}
	if ferr := src.failed.Load(); ferr != nil {
		return fmt.Errorf("backup: read source: %w", *ferr)
	}
	got, err := s.exec(ctx, []string{"stat", "-c", "%s", "--", tmp})
	if err != nil {
		return err
	}
	if size, _ := strconv.ParseInt(strings.TrimSpace(got), 10, 64); size != src.n.Load() {
		return fmt.Errorf("backup: the share kept %d of %d bytes", size, src.n.Load())
	}
	_, err = s.exec(ctx, []string{"mv", "-f", "--", tmp, dst})
	return err
}

func (r Routed) shareUpload(ctx context.Context, d Destination, key string, rd io.Reader) error {
	s, err := r.openShare(ctx, d)
	if err != nil {
		return err
	}
	defer s.close()
	return s.put(ctx, key, rd)
}

func (r Routed) shareDownload(ctx context.Context, d Destination, key string) (io.ReadCloser, error) {
	s, err := r.openShare(ctx, d)
	if err != nil {
		return nil, err
	}
	src, err := s.path(key)
	if err != nil {
		s.close()
		return nil, err
	}
	rc, err := s.rt.Exec(ctx, s.id, []string{"cat", "--", src})
	if err != nil {
		s.close()
		return nil, s.clean(err)
	}
	return resticDump{ReadCloser: rc, sess: s.resticSession}, nil
}

func (r Routed) shareDelete(ctx context.Context, d Destination, key string) error {
	s, err := r.openShare(ctx, d)
	if err != nil {
		return err
	}
	defer s.close()
	target, err := s.path(key)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, []string{"rm", "-f", "--", target})
	return err
}

func (r Routed) shareList(ctx context.Context, d Destination, prefix string) ([]RemoteObject, error) {
	s, err := r.openShare(ctx, d)
	if err != nil {
		return nil, err
	}
	defer s.close()
	// The repository and unfinished uploads are not stored objects.
	out, err := s.exec(ctx, []string{"sh", "-c",
		`[ -d "$1" ] || exit 0; cd -- "$1" && find . -type d -name "$2" -prune -o -type f ! -name "*$3" -exec stat -c '%s %n' {} +`,
		"sh", s.root, resticRepoDir, sharePartSuffix})
	if err != nil {
		return nil, err
	}
	return parseShareList(out, prefix), nil
}

func parseShareList(out, prefix string) []RemoteObject {
	var objs []RemoteObject
	for _, line := range strings.Split(out, "\n") {
		size, name, ok := strings.Cut(line, " ")
		n, err := strconv.ParseInt(size, 10, 64)
		key := strings.TrimPrefix(name, "./")
		if !ok || err != nil || !strings.HasPrefix(key, prefix) {
			continue
		}
		objs = append(objs, RemoteObject{Key: key, Size: n})
	}
	return objs
}

// shareProbe writes, reads back and deletes a tiny file, then reads free space.
func (r Routed) shareProbe(ctx context.Context, d Destination) (TestReport, error) {
	start := time.Now()
	s, err := r.openShare(ctx, d)
	if err != nil {
		return TestReport{}, err
	}
	defer s.close()
	suffix, err := randomSuffix()
	if err != nil {
		return TestReport{}, err
	}
	key := shareProbeName + "-" + suffix
	full, err := s.path(key)
	if err != nil {
		return TestReport{}, err
	}
	remove, cleanup := probeRemover(ctx, func(ctx context.Context) error {
		_, err := s.exec(ctx, []string{"rm", "-f", "--", full})
		return err
	})
	defer cleanup()
	if err := s.put(ctx, key, strings.NewReader("ok")); err != nil {
		return TestReport{}, fmt.Errorf("backup: write to the share: %w", err)
	}
	got, err := s.exec(ctx, []string{"cat", "--", full})
	if err != nil || got != "ok" {
		return TestReport{}, errors.New("backup: the share did not read back what was written")
	}
	if err := remove(); err != nil {
		return TestReport{}, fmt.Errorf("backup: delete from the share: %w", err)
	}
	report := TestReport{OK: true, LatencyMs: time.Since(start).Milliseconds()}
	if df, err := s.exec(ctx, []string{"df", "-Pk", s.root}); err == nil {
		report.FreeBytes = dfFreeBytes(df)
	}
	return report, nil
}

// shareCheck mounts the share and lists the folder; a folder not created yet is fine.
func (r Routed) shareCheck(ctx context.Context, d Destination) error {
	s, err := r.openShare(ctx, d)
	if err != nil {
		return err
	}
	defer s.close()
	if _, err := s.exec(ctx, []string{"sh", "-c", `test ! -e "$1" || ls -- "$1" >/dev/null`, "sh", s.root}); err != nil {
		return fmt.Errorf("backup: read the share: %w", err)
	}
	return nil
}

func dfFreeBytes(out string) *int64 {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	fields := strings.Fields(lines[len(lines)-1])
	if len(lines) < 2 || len(fields) < 4 {
		return nil
	}
	kb, err := strconv.ParseInt(fields[len(fields)-3], 10, 64)
	if err != nil {
		return nil
	}
	free := kb * 1024
	return &free
}
