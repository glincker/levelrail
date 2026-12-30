package restore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Steps of a swap, in order.
const (
	StepHolding  = "holding"
	StepSwapping = "swapping"
	StepSwapped  = "swapped"

	stateFile = "vm-import.json"
)

// State is the record of an unfinished import.
type State struct {
	Step    string        `json:"step"`
	Backup  string        `json:"backup"`
	Targets []StateTarget `json:"targets"`
	Stopped []string      `json:"stopped"`
}

// StateTarget is one replaced folder; its old copy is Backup/<index>.
type StateTarget struct {
	Label  string `json:"label"`
	Live   string `json:"live"`
	Create string `json:"create,omitempty"`
}

// StatePath is where the record lives under the private data folder.
func StatePath(dataDir string) string { return filepath.Join(dataDir, stateFile) }

// SaveState writes the record so it survives a power loss; nil removes it.
func SaveState(dataDir string, st *State) (err error) {
	// ref: a02fffdd2c40
	if st == nil {
		if err := os.Remove(StatePath(dataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return syncDir(dataDir)
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dataDir, "."+stateFile+"-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() //nolint:gosec // temp file we created
	_, werr := tmp.Write(raw)
	if err := errors.Join(werr, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), StatePath(dataDir)); err != nil {
		return err
	}
	return syncDir(dataDir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // our data dir
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// LoadState returns nil when no import is unfinished.
func LoadState(dataDir string) (*State, error) {
	raw, err := os.ReadFile(StatePath(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("read %s: %w", StatePath(dataDir), err)
	}
	return &st, nil
}
