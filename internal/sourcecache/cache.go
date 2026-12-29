package sourcecache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/glincker/levelrail/internal/frameworks"
	"github.com/glincker/levelrail/internal/gitsshkey"
)

const lastUsedFile = ".last_used"

// Checkout is a source tree materialized from the mirror. Cleanup removes
// the working tree and releases the mirror for pruning.
type Checkout struct {
	Dir    string
	Commit string
	// FromCache is true when no network call was made.
	FromCache bool
	cleanup   func()
}

// Cleanup is safe to call more than once.
func (c Checkout) Cleanup() {
	if c.cleanup != nil {
		c.cleanup()
	}
}

type offlineKey struct{}

// WithOffline makes Checkout resolve only from the mirror and never contact
// the git host.
func WithOffline(ctx context.Context) context.Context {
	return context.WithValue(ctx, offlineKey{}, true)
}

// IsOffline reports whether ctx came from WithOffline.
func IsOffline(ctx context.Context) bool {
	v, _ := ctx.Value(offlineKey{}).(bool)
	return v
}

type scopeKey struct{}

// WithScope names the credential identity a Checkout runs under (never the
// token value, which rotates). Mirrors are only shared within one scope.
func WithScope(ctx context.Context, scope string) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}

type keepSymlinksKey struct{}

// WithKeptSymlinks leaves every symlink in the checkout, for a caller that
// refuses links itself and must see them to do so.
func WithKeptSymlinks(ctx context.Context) context.Context {
	return context.WithValue(ctx, keepSymlinksKey{}, true)
}

type authKey struct{}

// WithAuth overrides the token-derived auth for one Checkout, used for SSH
// deploy keys so the key never travels as a token string.
func WithAuth(ctx context.Context, auth transport.AuthMethod) context.Context {
	return context.WithValue(ctx, authKey{}, auth)
}

type authErrKey struct{}

// WithAuthError makes every fetch under ctx fail with err, so a caller that
// could not build the credential it promised never falls back to ambient auth.
func WithAuthError(ctx context.Context, err error) context.Context {
	return context.WithValue(ctx, authErrKey{}, err)
}

func authErrOf(ctx context.Context) error {
	err, _ := ctx.Value(authErrKey{}).(error)
	return err
}

// ErrSSHAuthRequired is returned for an SSH repository with no deploy key.
// The ssh transport would otherwise use the ssh-agent and known_hosts of the
// control plane's own user.
var ErrSSHAuthRequired = errors.New("sourcecache: ssh repository needs a deploy key with a pinned host key")

func authOf(ctx context.Context) transport.AuthMethod {
	v, _ := ctx.Value(authKey{}).(transport.AuthMethod)
	return v
}

// TokenUsername is the basic auth user a token goes with: Bitbucket Cloud
// rejects any other name, the other hosts accept any non-empty one.
func TokenUsername(repoURL string) string {
	if u, err := url.Parse(repoURL); err == nil && strings.EqualFold(u.Hostname(), "bitbucket.org") {
		return "x-token-auth"
	}
	return "x-access-token"
}

// RemoteAuth is the auth a one-off remote call outside the cache uses: the
// ctx auth or its error, ErrSSHAuthRequired for ssh with none, else the token.
func RemoteAuth(ctx context.Context, repoURL, token string) (transport.AuthMethod, error) {
	if err := authErrOf(ctx); err != nil {
		return nil, err
	}
	if a := authOf(ctx); a != nil {
		return a, nil
	}
	if gitsshkey.IsSSHURL(repoURL) {
		return nil, ErrSSHAuthRequired
	}
	if token != "" {
		return &githttp.BasicAuth{Username: TokenUsername(repoURL), Password: token}, nil
	}
	return nil, nil
}

// ScopeOf returns the credential scope WithScope attached, if any.
func ScopeOf(ctx context.Context) string { return scopeOf(ctx) }

func scopeOf(ctx context.Context) string {
	v, _ := ctx.Value(scopeKey{}).(string)
	return v
}

type mirrorState struct {
	fetchMu sync.Mutex
	users   int
}

// Cache is the bounded source mirror plus the git host health it observes.
type Cache struct {
	cfg    Config
	log    *slog.Logger
	health *health

	mu      sync.Mutex
	mirrors map[string]*mirrorState
	// dropped holds the removed links of each live checkout directory.
	dropped map[string][]string

	fetchFn func(ctx context.Context, repo *git.Repository, auth transport.AuthMethod) error
	sleep   func(ctx context.Context, d time.Duration) error
	probeFn func(ctx context.Context, repoURL string) error
	now     func() time.Time
	export  func(mirrorDir string, commit plumbing.Hash, dest string) error
	// removeDir deletes a pruned mirror; a seam for tests.
	removeDir func(dir string) error
	// subFetch and lfsClient are seams for tests; nil means the real ones.
	subFetch  subFetchFunc
	lfsClient *http.Client
}

// New builds a Cache; a nil logger discards logs.
func New(cfg Config, log *slog.Logger) *Cache {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	c := &Cache{cfg: cfg.withDefaults(), log: log, health: newHealth(), mirrors: map[string]*mirrorState{}, dropped: map[string][]string{}, now: time.Now}
	c.fetchFn = defaultFetch
	c.sleep = sleepCtx
	c.probeFn = defaultProbe
	c.export = exportWorktree
	c.removeDir = os.RemoveAll
	sparseSweepOnce.Do(func() { SweepSparseTemp(sparseSweepAge()) })
	return c
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Checkout materializes ref of repoURL into a fresh temp directory. A full
// commit hash already in the mirror never touches the network. Any other
// ref is refreshed first, so a moved branch is never served stale; when the
// host is down that fails with ErrHostUnreachable. Under WithOffline only
// the mirror is read.
func (c *Cache) Checkout(ctx context.Context, repoURL, ref, token string) (Checkout, error) {
	mirrorDir, release, err := c.acquire(repoURL, scopeOf(ctx))
	if err != nil {
		return Checkout{}, err
	}
	fail := func(err error) (Checkout, error) {
		release()
		return Checkout{}, err
	}

	repo, err := c.openMirror(mirrorDir)
	if err != nil {
		return fail(err)
	}
	hash, ok := resolve(repo, ref)
	fromCache := ok && isFullHash(ref)
	if IsOffline(ctx) {
		if !ok {
			return fail(fmt.Errorf("%w: %s", ErrNotCached, shortRef(ref)))
		}
		fromCache = true
	} else if !fromCache {
		if err := c.refresh(ctx, repoURL, token, mirrorDir, repo); err != nil {
			return fail(err)
		}
		if repo, err = git.PlainOpen(mirrorDir); err != nil {
			return fail(fmt.Errorf("sourcecache: reopen mirror: %w", err))
		}
		if c.overBudget(ctx, mirrorDir, release) {
			return Checkout{}, ErrOverBudget
		}
		if hash, ok = resolve(repo, ref); !ok {
			return fail(fmt.Errorf("%w: %s", ErrCommitNotFound, shortRef(ref)))
		}
	}

	dest, err := os.MkdirTemp("", "levelrail-src-*")
	if err != nil {
		return fail(fmt.Errorf("sourcecache: create checkout dir: %w", err))
	}
	if err := c.export(mirrorDir, hash, dest); err != nil {
		_ = os.RemoveAll(dest)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			return fail(fmt.Errorf("%w: %s", ErrCommitNotFound, shortRef(ref)))
		}
		return fail(fmt.Errorf("sourcecache: check out %s: %w", shortRef(ref), err))
	}
	if err := c.dropEscapingSymlinks(ctx, dest); err != nil {
		_ = c.removeCheckout(dest)
		return fail(err)
	}
	if ex, ok := extrasOf(ctx); ok {
		// Extras never read the mirror, so let it be pruned or fetched meanwhile.
		c.touch(mirrorDir)
		release()
		if err := c.checkoutExtras(ctx, dest, repoURL, token, ex); err != nil {
			_ = c.removeCheckout(dest)
			return Checkout{}, err
		}
	}
	c.touch(mirrorDir)
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			if rmErr := c.removeCheckout(dest); rmErr != nil {
				c.log.Error("sourcecache: remove checkout dir failed", slog.String("dir", dest), slog.String("error", rmErr.Error()))
			}
			release()
		})
	}
	return Checkout{Dir: dest, Commit: hash.String(), FromCache: fromCache, cleanup: cleanup}, nil
}

// dropEscapingSymlinks removes links that leave the checkout at dest, so
// nothing that later opens a file of it can be led outside.
func (c *Cache) dropEscapingSymlinks(ctx context.Context, dest string) error {
	if keep, _ := ctx.Value(keepSymlinksKey{}).(bool); keep {
		return nil
	}
	dropped, err := frameworks.DropEscapingSymlinks(dest)
	if err != nil {
		return fmt.Errorf("sourcecache: %w", err)
	}
	if len(dropped) > 0 {
		c.log.Warn("sourcecache: removed symlinks that leave the checkout", slog.Int("count", len(dropped)), slog.String("first", dropped[0]))
		c.mu.Lock()
		c.dropped[dest] = append(c.dropped[dest], dropped...)
		c.mu.Unlock()
	}
	return nil
}

// DroppedLinksNote is a build log line about the links removed from the
// checkout at dir, empty when there were none.
func (c *Cache) DroppedLinksNote(dir string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return frameworks.DroppedLinksNote(c.dropped[dir])
}

func (c *Cache) removeCheckout(dir string) error {
	c.mu.Lock()
	delete(c.dropped, dir)
	c.mu.Unlock()
	return os.RemoveAll(dir)
}

// acquire returns the mirror directory for repoURL and marks it in use.
func (c *Cache) acquire(repoURL, scope string) (dir string, release func(), err error) {
	base := c.cfg.Dir
	if base == "" {
		tmp, err := os.MkdirTemp("", "levelrail-mirror-*")
		if err != nil {
			return "", nil, fmt.Errorf("sourcecache: create temp mirror: %w", err)
		}
		return filepath.Join(tmp, "m"), func() { _ = os.RemoveAll(tmp) }, nil
	}
	key := mirrorKey(repoURL, scope)
	st := c.stateFor(key)
	c.mu.Lock()
	st.users++
	c.mu.Unlock()
	var once sync.Once
	return filepath.Join(base, key), func() {
		once.Do(func() {
			c.mu.Lock()
			st.users--
			c.mu.Unlock()
		})
	}, nil
}

func (c *Cache) stateFor(key string) *mirrorState {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := c.mirrors[key]
	if st == nil {
		st = &mirrorState{}
		c.mirrors[key] = st
	}
	return st
}

func (c *Cache) openMirror(dir string) (*git.Repository, error) {
	if repo, err := git.PlainOpen(dir); err == nil {
		return repo, nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("sourcecache: create mirror dir: %w", err)
	}
	repo, err := git.PlainInit(dir, true)
	if err != nil {
		return nil, fmt.Errorf("sourcecache: init mirror: %w", err)
	}
	return repo, nil
}

func (c *Cache) touch(dir string) {
	p := filepath.Join(dir, lastUsedFile)
	now := c.now()
	if err := os.WriteFile(p, nil, 0o600); err == nil {
		_ = os.Chtimes(p, now, now)
	}
}

func isFullHash(ref string) bool {
	if len(ref) != 40 {
		return false
	}
	_, err := hex.DecodeString(ref)
	return err == nil
}

func shortRef(ref string) string {
	if isFullHash(ref) {
		return ref[:12]
	}
	return ref
}

func resolve(repo *git.Repository, ref string) (plumbing.Hash, bool) {
	if isFullHash(ref) {
		h := plumbing.NewHash(ref)
		if _, err := repo.CommitObject(h); err != nil {
			return plumbing.ZeroHash, false
		}
		return h, true
	}
	for _, rev := range []string{ref, "refs/remotes/origin/" + ref} {
		if h, err := repo.ResolveRevision(plumbing.Revision(rev)); err == nil {
			if cm, cerr := repo.CommitObject(*h); cerr == nil {
				return cm.Hash, true
			}
		}
	}
	return plumbing.ZeroHash, false
}

// pushMirrorPrefix marks mirrors filled by git push, which hold local data
// and no remote credential, so they keep their original key.
const pushMirrorPrefix = "push://local/"

// mirrorKey separates mirrors by credential scope so a cached private commit
// is only served to callers using the credential that fetched it.
func mirrorKey(repoURL, scope string) string {
	if strings.HasPrefix(repoURL, pushMirrorPrefix) {
		sum := sha256.Sum256([]byte(normalizeURL(repoURL)))
		return hex.EncodeToString(sum[:16])
	}
	sum := sha256.Sum256([]byte(normalizeURL(repoURL) + "\x00" + scope))
	return hex.EncodeToString(sum[:16])
}

func normalizeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(raw, "/"), ".git"))
	}
	p := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	return strings.ToLower(u.Scheme + "://" + u.Host + p)
}

func authFor(repoURL, token string) transport.AuthMethod {
	if token != "" {
		return &githttp.BasicAuth{Username: TokenUsername(repoURL), Password: token}
	}
	if u, err := url.Parse(repoURL); err == nil && u.User != nil {
		if pw, ok := u.User.Password(); ok {
			return &githttp.BasicAuth{Username: u.User.Username(), Password: pw}
		}
	}
	return nil
}

// cleanURL drops any credentials so they are never written to the mirror.
func cleanURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = nil
	return u.String()
}

// checkoutExtras fetches submodules and LFS objects; both need the host, so
// an offline checkout of such a source fails instead of building empty dirs.
func (c *Cache) checkoutExtras(ctx context.Context, dest, repoURL, token string, ex Extras) error {
	if IsOffline(ctx) {
		return fmt.Errorf("%w: %w", ErrNotCached, errExtrasNeedsNetwork)
	}
	auth := authOf(ctx)
	if auth == nil {
		auth = authFor(repoURL, token)
	}
	return c.fetchExtras(ctx, dest, repoURL, auth, ex)
}
