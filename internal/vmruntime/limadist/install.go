package limadist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/mirror"
)

const (
	defaultTimeout = 30 * time.Minute
	defaultStall   = 60 * time.Second
	stagingPrefix  = ".staging-"
	lockName       = ".lock"
	fileMode       = 0o600
)

var (
	// ErrBusy means another process is installing right now.
	ErrBusy = errors.New("another Lima install is already running")
	// ErrChecksum means the archive is not the pinned release.
	ErrChecksum = errors.New("the download does not match the pinned checksum")
)

// Options configures Install. The expected checksum is deliberately not among them.
type Options struct {
	DataDir  string
	Arch     string // Go architecture name
	BaseURL  string // empty means the official release page
	Mirror   string // APP_DOWNLOAD_MIRROR, tried before the official page; unused with BaseURL
	File     string // a local archive used instead of downloading
	Timeout  time.Duration
	Stall    time.Duration
	Client   *http.Client
	Progress func(done, total int64)

	asset *Asset // tests only
}

// OptionsFromEnv reads the mirror and time limits.
func OptionsFromEnv(dataDir, arch string, lookup func(string) (string, bool)) (Options, error) {
	// ref: e9cf2dc0f9ed
	o := Options{DataDir: dataDir, Arch: arch, Timeout: defaultTimeout, Stall: defaultStall}
	if v, ok := lookup(EnvBaseURL); ok {
		o.BaseURL = strings.TrimSpace(v)
	}
	if v, ok := lookup(mirror.Env); ok {
		o.Mirror = strings.TrimSpace(v)
	}
	if v, ok := lookup(EnvFile); ok {
		o.File = strings.TrimSpace(v)
	}
	for _, d := range []struct {
		name string
		dst  *time.Duration
	}{{EnvTimeout, &o.Timeout}, {EnvStall, &o.Stall}} {
		v, ok := lookup(d.name)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		n, err := time.ParseDuration(strings.TrimSpace(v))
		if err != nil || n <= 0 {
			return o, fmt.Errorf("%s: %q is not a positive duration", d.name, v)
		}
		*d.dst = n
	}
	return o, nil
}

// URL is the address the archive for a is fetched from.
func (o Options) URL(a Asset) (string, error) {
	base := o.BaseURL
	if base == "" {
		base = defaultBaseURL
	}
	u, err := url.Parse(strings.TrimRight(base, "/") + "/v" + Version + "/" + a.Name)
	if err != nil {
		// The parse error is dropped: it quotes the whole value, password included.
		return "", fmt.Errorf("%s is not a valid address", EnvBaseURL)
	}
	if !mirror.Secure(u) {
		return "", fmt.Errorf("%s must be an https address", EnvBaseURL)
	}
	return u.String(), nil
}

// sources lists the addresses to try in order. An explicit base replaces both the mirror and
// the official page.
func (o Options) sources(a Asset) ([]string, error) {
	address, err := o.URL(a)
	if err != nil || o.BaseURL != "" {
		return []string{address}, err
	}
	return mirror.Candidates(o.Mirror, address)
}

// Install fetches, verifies and unpacks the pinned release, and returns its limactl. The tree
// appears under its version name only once complete; an interrupted download resumes next time.
func Install(ctx context.Context, o Options) (string, error) {
	var a Asset
	if o.asset != nil {
		a = *o.asset
	} else {
		var err error
		if a, err = AssetFor(o.Arch); err != nil {
			return "", err
		}
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if o.Stall <= 0 {
		o.Stall = defaultStall
	}
	var addresses []string
	if o.File == "" {
		var err error
		if addresses, err = o.sources(a); err != nil {
			return "", err
		}
	}
	root := filepath.Join(o.DataDir, distDir)
	if err := privateDir(root); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(root, lockName), os.O_CREATE|os.O_RDWR, fileMode) //nolint:gosec // our data dir
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }()
	if !vmruntime.TryLockFile(lock) {
		return "", ErrBusy
	}
	final := PinnedPath(o.DataDir)
	part := PartPath(o.DataDir, a)
	if fi, err := os.Stat(final); err == nil && fi.Mode().IsRegular() {
		_ = os.Remove(part)
		return final, nil
	}
	if err := removeStaging(root); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	var f *os.File
	if o.File != "" {
		f, err = localArchive(o.File, a)
	} else {
		f, err = fromSources(ctx, o, a, addresses, part)
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	if err := unpack(root, f); err != nil {
		return "", err
	}
	_ = os.Remove(part)
	return final, nil
}

// localArchive opens the operator's own copy, held to the same pinned checksum as a download.
func localArchive(path string, a Asset) (*os.File, error) {
	f, err := os.Open(path) //nolint:gosec // the operator's own file, checksum pinned
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvFile, err)
	}
	ok, err := matches(f, a)
	if err == nil && !ok {
		err = fmt.Errorf("%s: %s is not %s: %w", EnvFile, path, a.Name, ErrChecksum)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// fromSources returns the first verified archive. A failure names each host and address tried.
func fromSources(ctx context.Context, o Options, a Asset, addresses []string, part string) (*os.File, error) {
	var failed []error
	for _, address := range addresses {
		f, err := verified(ctx, o, a, address, part)
		if err == nil {
			return f, nil
		}
		// The address may carry a mirror password, which must not reach a log.
		host, shown := "the download server", "the archive"
		if u, perr := url.Parse(address); perr == nil {
			host, shown = u.Host, u.Redacted()
		}
		failed = append(failed, fmt.Errorf("%s did not serve %s: %w", host, shown, err))
		if ctx.Err() != nil {
			break
		}
	}
	failed = append(failed, fmt.Errorf("if it is blocked, set %s, or download the archive elsewhere and set %s to its path", mirror.Env, EnvFile))
	return nil, errors.Join(failed...)
}

// unpack extracts into a staging folder and renames it into place in one step.
func unpack(root string, archive io.Reader) error {
	staging, err := os.MkdirTemp(root, stagingPrefix+"*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := extract(staging, archive); err != nil {
		return fmt.Errorf("unpack Lima: %w", err)
	}
	fi, err := os.Stat(filepath.Join(staging, filepath.FromSlash(limactlRel)))
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o100 == 0 {
		return errors.New("unpack Lima: the archive has no runnable limactl")
	}
	target := filepath.Join(root, Version)
	// A leftover without a limactl was not made by a finished install.
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	return os.Rename(staging, target)
}

// verified returns the open partial file once its content matches. The caller unpacks from this
// same handle, so what is checked is what is unpacked. A bad resumed file is fetched once more.
func verified(ctx context.Context, o Options, a Asset, address, part string) (*os.File, error) {
	for attempt := 0; ; attempt++ {
		f, resumed, err := fetch(ctx, o, a, address, part)
		if err != nil {
			return nil, err
		}
		ok, err := matches(f, a)
		if err == nil && ok {
			return f, nil
		}
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		if err := os.Remove(part); err != nil {
			return nil, err
		}
		if !resumed || attempt > 0 {
			return nil, ErrChecksum
		}
	}
}

func matches(f *os.File, a Asset) (bool, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return false, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return n == a.Size && hex.EncodeToString(h.Sum(nil)) == a.SHA256, nil
}

// fetch completes the partial file. resumed reports that earlier bytes were kept.
func fetch(ctx context.Context, o Options, a Asset, address, part string) (f *os.File, resumed bool, err error) {
	if fi, lerr := os.Lstat(part); lerr == nil && (!fi.Mode().IsRegular() || fi.Size() > a.Size) {
		if err := os.RemoveAll(part); err != nil {
			return nil, false, err
		}
	}
	f, err = os.OpenFile(part, os.O_CREATE|os.O_RDWR, fileMode) //nolint:gosec // our data dir
	if err != nil {
		return nil, false, err
	}
	have, err := f.Seek(0, io.SeekEnd)
	if err == nil && have < a.Size {
		resumed, err = download(ctx, o, a, address, f, have)
	} else {
		resumed = have > 0
	}
	if err != nil {
		_ = f.Close()
		return nil, false, err
	}
	return f, resumed, nil
}

func download(ctx context.Context, o Options, a Asset, address string, f *os.File, have int64) (bool, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stalled := time.AfterFunc(o.Stall, func() { cancel(fmt.Errorf("no data for %s", o.Stall)) })
	defer stalled.Stop()
	resp, have, err := request(ctx, o.Client, address, have)
	if err != nil {
		return false, interrupted(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body := io.Reader(resp.Body)
	if have == 0 {
		// A redirect may have moved the request, so name the host that answered.
		if body, err = sniff(resp.Body, resp.Request.URL.Host); err != nil {
			_ = os.Remove(f.Name())
			return false, err
		}
	}
	if err := f.Truncate(have); err != nil {
		return false, err
	}
	if _, err := f.Seek(have, io.SeekStart); err != nil {
		return false, err
	}
	w := &progressWriter{w: f, done: have, total: a.Size, report: o.Progress, alive: func() { stalled.Reset(o.Stall) }}
	w.notify()
	// One byte over the pinned size is enough to know the server sends something else.
	if _, err := io.Copy(w, io.LimitReader(body, a.Size-have+1)); err != nil {
		return false, interrupted(ctx, err)
	}
	if w.done > a.Size {
		_ = os.Remove(f.Name())
		return false, ErrChecksum
	}
	if w.done < a.Size {
		return false, interrupted(ctx, io.ErrUnexpectedEOF)
	}
	return have > 0, nil
}

func interrupted(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	return fmt.Errorf("download interrupted (run it again to resume): %w", err)
}

// request asks for the bytes after have, and returns the offset the answer really starts at.
func request(ctx context.Context, client *http.Client, address string, have int64) (*http.Response, int64, error) {
	if client == nil {
		client = &http.Client{CheckRedirect: httpsOnly}
	}
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, 0, err
		}
		if have > 0 {
			req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
		}
		resp, err := client.Do(req) //nolint:gosec // the release page or the operator's mirror; content is checksum pinned
		if err != nil {
			return nil, 0, err
		}
		switch {
		case resp.StatusCode == http.StatusOK:
			return resp, 0, nil
		case have > 0 && resp.StatusCode == http.StatusPartialContent &&
			strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(have, 10)+"-"):
			return resp, have, nil
		}
		_ = resp.Body.Close()
		if have == 0 {
			return nil, 0, fmt.Errorf("the download server answered %s", resp.Status)
		}
		have = 0 // the range was not honoured, start over
	}
}

func httpsOnly(req *http.Request, via []*http.Request) error {
	const maxRedirects = 10
	if len(via) >= maxRedirects {
		return errors.New("too many redirects")
	}
	if !mirror.Secure(req.URL) {
		return errors.New("redirect to a plain http address refused")
	}
	return nil
}

type progressWriter struct {
	w           io.Writer
	done, total int64
	report      func(done, total int64)
	alive       func()
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.alive()
	n, err := p.w.Write(b)
	p.done += int64(n)
	p.notify()
	return n, err
}

func (p *progressWriter) notify() {
	if p.report != nil {
		p.report(p.done, p.total)
	}
}

// privateDir creates dir and refuses a symlink, which could redirect what is later executed.
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s must be a real directory, not a symlink or file", dir)
	}
	return nil
}

func removeStaging(root string) error {
	old, err := filepath.Glob(filepath.Join(root, stagingPrefix+"*"))
	if err != nil {
		return err
	}
	for _, p := range old {
		if err := os.RemoveAll(p); err != nil {
			return err
		}
	}
	return nil
}
