package peerbackup

import (
	"errors"
	"io/fs"
	"os"
	"sync"
)

var (
	errQuota = errors.New("peerbackup: quota used up")
	errBusy  = errors.New("peerbackup: too many uploads at once")
)

// Tracker shares each peer's usage between its concurrent uploads, so together they cannot pass the quota.
type Tracker struct {
	mu    sync.Mutex
	peers map[string]*usage
}

type usage struct {
	puts int
	used int64
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker { return &Tracker{peers: map[string]*usage{}} }

// begin takes an upload slot. Usage is measured from disk whenever the peer was idle.
func (t *Tracker) begin(dir string, root *os.Root, maxPuts int) (*usage, error) {
	// ref: 38f061b09adc
	t.mu.Lock()
	defer t.mu.Unlock()
	u := t.peers[dir]
	if u == nil {
		n, err := treeSize(root)
		if err != nil {
			return nil, err
		}
		u = &usage{used: n}
		t.peers[dir] = u
	}
	if maxPuts > 0 && u.puts >= maxPuts {
		return nil, errBusy
	}
	u.puts++
	return u, nil
}

func (t *Tracker) end(dir string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if u := t.peers[dir]; u != nil {
		if u.puts--; u.puts <= 0 {
			delete(t.peers, dir)
		}
	}
}

// add changes the usage and returns the new total.
func (t *Tracker) add(u *usage, n int64) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	u.used += n
	return u.used
}

func treeSize(root *os.Root) (int64, error) {
	var total int64
	err := fs.WalkDir(root.FS(), ".", func(_ string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}
