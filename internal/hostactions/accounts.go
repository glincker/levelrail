// Package hostactions performs changes on the control plane's own host.
package hostactions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/store"
)

// Undo kinds.
const (
	UndoKey  = "key"
	UndoLock = "lock"
)

// Account action errors.
var (
	ErrNoSuchAccount = errors.New("hostactions: no such account")
	ErrNoSuchKey     = errors.New("hostactions: the account has no key with that fingerprint")
	ErrRootLock      = errors.New("hostactions: the root account cannot be locked")
	ErrLastKey       = errors.New("hostactions: this is the only SSH key left on the server")
	ErrExpiryUnknown = errors.New("hostactions: the account's expiry date could not be read, so a lock could not be undone")
	ErrNoUndo        = errors.New("hostactions: nothing to confirm, it may already have been reverted")
)

const (
	firstLoginUID = 1000
	maxKeyBytes   = 1 << 20
)

var keyFiles = []string{".ssh/authorized_keys", ".ssh/authorized_keys2"}

// Key is one authorized key; the key material is never returned.
type Key struct {
	Fingerprint, Type, Comment, FirstSeen string
}

// Account is one login of this host.
type Account struct {
	Name, Home, Shell, FirstSeen string
	UID                          int
	Admin                        bool
	Keys                         []Key
}

// Store keeps first-seen times and pending reverts.
type Store interface {
	SeeAccountSubjects(ctx context.Context, nodeID string, subjects []string, now string) (map[string]string, error)
	SaveAccountUndo(ctx context.Context, u store.AccountUndo) error
	ListAccountUndos(ctx context.Context) ([]store.AccountUndo, error)
	DeleteAccountUndo(ctx context.Context, id string) (bool, error)
}

// Accounts lists and removes logins, reverting each removal unless it is confirmed in time.
type Accounts struct {
	Store Store
	// Root is the filesystem root, "/" when empty.
	Root   string
	Window func(ctx context.Context) time.Duration
	// Run executes a host command; nil uses os/exec.
	Run func(ctx context.Context, name string, args ...string) error

	mu sync.Mutex
}

func (a *Accounts) root() string {
	// ref: ec00c7af2464
	if a.Root == "" {
		return "/"
	}
	return a.Root
}

func (a *Accounts) run(ctx context.Context, name string, args ...string) error {
	if a.Run != nil {
		return a.Run(ctx, name, args...)
	}
	if out, err := exec.CommandContext(ctx, name, args...).CombinedOutput(); err != nil { //nolint:gosec // fixed command, username checked against passwd
		return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// openHome confines every key file access to the home directory, so a planted symlink cannot redirect a root write.
func (a *Accounts) openHome(home string) (*os.Root, error) {
	return os.OpenRoot(filepath.Join(a.root(), path.Clean("/"+home)))
}

func readFile(r *os.Root, name string) ([]byte, fs.FileInfo, error) {
	info, err := r.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxKeyBytes {
		return nil, nil, fmt.Errorf("hostactions: %s is not a regular key file", name)
	}
	f, err := r.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxKeyBytes))
	return b, info, err
}

// replaceFile writes through a new file with the old owner and mode, then renames it over.
func replaceFile(r *os.Root, name string, content []byte, info fs.FileInfo) error {
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	tmp := name + "." + hex.EncodeToString(suffix)
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	if err == nil {
		err = keepOwner(f, info)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = r.Rename(tmp, name)
	}
	if err != nil {
		_ = r.Remove(tmp)
	}
	return err
}

func (a *Accounts) keys(home string) []Key {
	r, err := a.openHome(home)
	if err != nil {
		return nil
	}
	defer func() { _ = r.Close() }()
	var out []Key
	for _, name := range keyFiles {
		b, _, err := readFile(r, name)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			pub, comment, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
			if err != nil || strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			out = append(out, Key{Fingerprint: ssh.FingerprintSHA256(pub), Type: pub.Type(), Comment: comment})
		}
	}
	return out
}

func (a *Accounts) admins() map[string]bool {
	out := map[string]bool{"root": true}
	b, err := os.ReadFile(filepath.Join(a.root(), "etc/group")) //nolint:gosec // fixed name under the root
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ":")
		if len(f) == 4 && (f[0] == "sudo" || f[0] == "wheel") {
			for _, n := range strings.Split(f[3], ",") {
				out[strings.TrimSpace(n)] = true
			}
		}
	}
	return out
}

func (a *Accounts) scan() ([]Account, error) {
	b, err := os.ReadFile(filepath.Join(a.root(), "etc/passwd")) //nolint:gosec // fixed name under the root
	if err != nil {
		return nil, fmt.Errorf("hostactions: read accounts: %w", err)
	}
	admins := a.admins()
	var out []Account
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 7 || f[0] == "" || strings.ContainsAny(f[0][:1], "#+-") || !path.IsAbs(f[5]) {
			continue
		}
		uid, err := strconv.Atoi(f[2])
		if err != nil {
			continue
		}
		acc := Account{Name: f[0], Home: f[5], Shell: f[6], UID: uid, Admin: uid == 0 || admins[f[0]], Keys: a.keys(f[5])}
		noLogin := strings.HasSuffix(acc.Shell, "nologin") || strings.HasSuffix(acc.Shell, "/false")
		// Service accounts matter only when they can log in.
		if len(acc.Keys) > 0 || uid == 0 || (uid >= firstLoginUID && !noLogin) {
			out = append(out, acc)
		}
	}
	return out, nil
}

// List returns the logins with the time each account and key was first seen.
func (a *Accounts) List(ctx context.Context, nodeID string) ([]Account, error) {
	accounts, err := a.scan()
	if err != nil {
		return nil, err
	}
	var subjects []string
	for _, acc := range accounts {
		subjects = append(subjects, "user:"+acc.Name)
		for _, k := range acc.Keys {
			subjects = append(subjects, "key:"+acc.Name+":"+k.Fingerprint)
		}
	}
	seen, err := a.Store.SeeAccountSubjects(ctx, nodeID, subjects, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return nil, err
	}
	for i := range accounts {
		accounts[i].FirstSeen = seen["user:"+accounts[i].Name]
		for j := range accounts[i].Keys {
			accounts[i].Keys[j].FirstSeen = seen["key:"+accounts[i].Name+":"+accounts[i].Keys[j].Fingerprint]
		}
	}
	return accounts, nil
}

func (a *Accounts) find(name string) (Account, int, error) {
	accounts, err := a.scan()
	if err != nil {
		return Account{}, 0, err
	}
	total := 0
	for _, acc := range accounts {
		total += len(acc.Keys)
	}
	i := slices.IndexFunc(accounts, func(x Account) bool { return x.Name == name })
	if i < 0 {
		return Account{}, total, ErrNoSuchAccount
	}
	return accounts[i], total, nil
}

func (a *Accounts) pending(ctx context.Context, nodeID, username, kind, removed string) (store.AccountUndo, error) {
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return store.AccountUndo{}, err
	}
	u := store.AccountUndo{ID: hex.EncodeToString(id), NodeID: nodeID, Username: username, Kind: kind, Removed: removed,
		Deadline: time.Now().Add(a.Window(ctx)).UTC().Format(time.RFC3339)}
	return u, a.Store.SaveAccountUndo(ctx, u)
}

// RemoveKey deletes every line holding the key. The undo is saved first, so a crash still reverts.
func (a *Accounts) RemoveKey(ctx context.Context, nodeID, username, fingerprint string) (store.AccountUndo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	acc, total, err := a.find(username)
	if err != nil {
		return store.AccountUndo{}, err
	}
	matches := 0
	for _, k := range acc.Keys {
		if k.Fingerprint == fingerprint {
			matches++
		}
	}
	if matches == 0 {
		return store.AccountUndo{}, ErrNoSuchKey
	}
	if matches >= total {
		return store.AccountUndo{}, ErrLastKey
	}
	r, err := a.openHome(acc.Home)
	if err != nil {
		return store.AccountUndo{}, err
	}
	defer func() { _ = r.Close() }()
	type edit struct {
		name string
		keep []string
		info fs.FileInfo
	}
	var edits []edit
	var removed []string
	for _, name := range keyFiles {
		b, info, err := readFile(r, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return store.AccountUndo{}, err
		}
		e := edit{name: name, info: info}
		found := false
		for _, line := range strings.Split(string(b), "\n") {
			pub, _, _, _, perr := ssh.ParseAuthorizedKey([]byte(line))
			if perr == nil && !strings.HasPrefix(strings.TrimSpace(line), "#") && ssh.FingerprintSHA256(pub) == fingerprint {
				removed, found = append(removed, line), true
				continue
			}
			e.keep = append(e.keep, line)
		}
		if found {
			edits = append(edits, e)
		}
	}
	u, err := a.pending(ctx, nodeID, username, UndoKey, strings.Join(removed, "\n"))
	if err != nil {
		return u, err
	}
	for _, e := range edits {
		if err := replaceFile(r, e.name, []byte(strings.Join(e.keep, "\n")), e.info); err != nil {
			return u, fmt.Errorf("hostactions: rewrite %s: %w", e.name, err)
		}
	}
	return u, nil
}

// expiry is the account's expiry field in shadow, empty when it never expires.
func (a *Accounts) expiry(username string) (string, error) {
	b, err := os.ReadFile(filepath.Join(a.root(), "etc/shadow")) //nolint:gosec // fixed name under the root
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrExpiryUnknown, err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if f[0] != username {
			continue
		}
		if len(f) < 9 {
			return "", ErrExpiryUnknown
		}
		if _, err := strconv.Atoi(f[7]); f[7] != "" && err != nil {
			return "", ErrExpiryUnknown
		}
		return f[7], nil
	}
	return "", ErrExpiryUnknown
}

// Lock expires the account, which blocks password and key logins.
func (a *Accounts) Lock(ctx context.Context, nodeID, username string) (store.AccountUndo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	acc, _, err := a.find(username)
	if err != nil {
		return store.AccountUndo{}, err
	}
	if acc.UID == 0 {
		return store.AccountUndo{}, ErrRootLock
	}
	undos, err := a.Store.ListAccountUndos(ctx)
	if err != nil {
		return store.AccountUndo{}, err
	}
	// A second lock would record the lock itself as the date to go back to.
	if i := slices.IndexFunc(undos, func(u store.AccountUndo) bool { return u.Kind == UndoLock && u.Username == username }); i >= 0 {
		return undos[i], nil
	}
	expiry, err := a.expiry(username)
	if err != nil {
		return store.AccountUndo{}, err
	}
	u, err := a.pending(ctx, nodeID, username, UndoLock, expiry)
	if err != nil {
		return u, err
	}
	return u, a.run(ctx, "usermod", "--expiredate", "1", acc.Name)
}

// Confirm keeps a removal; the admin has checked that login still works.
func (a *Accounts) Confirm(ctx context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	found, err := a.Store.DeleteAccountUndo(ctx, id)
	if err == nil && !found {
		return ErrNoUndo
	}
	return err
}

// Revert puts one removal back now.
func (a *Accounts) Revert(ctx context.Context, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	undos, err := a.Store.ListAccountUndos(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(undos, func(u store.AccountUndo) bool { return u.ID == id })
	if i < 0 {
		return ErrNoUndo
	}
	return a.revert(ctx, undos[i])
}

// Tick reverts every removal whose window has passed.
func (a *Accounts) Tick(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	undos, err := a.Store.ListAccountUndos(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, u := range undos {
		if deadline, err := time.Parse(time.RFC3339, u.Deadline); err != nil || time.Now().After(deadline) {
			errs = append(errs, a.revert(ctx, u))
		}
	}
	return errors.Join(errs...)
}

func (a *Accounts) revert(ctx context.Context, u store.AccountUndo) error {
	switch u.Kind {
	case UndoLock:
		if err := a.run(ctx, "usermod", "--expiredate", u.Removed, u.Username); err != nil {
			return err
		}
	case UndoKey:
		if err := a.restoreKey(u); err != nil {
			return err
		}
	}
	_, err := a.Store.DeleteAccountUndo(ctx, u.ID)
	return err
}

func (a *Accounts) restoreKey(u store.AccountUndo) error {
	acc, _, err := a.find(u.Username)
	if err != nil {
		return err
	}
	r, err := a.openHome(acc.Home)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	b, info, err := readFile(r, keyFiles[0])
	if err != nil {
		return err
	}
	content := strings.TrimRight(string(b), "\n") + "\n" + u.Removed + "\n"
	return replaceFile(r, keyFiles[0], []byte(strings.TrimLeft(content, "\n")), info)
}
