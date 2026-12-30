package cpbackup

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/objectstore"
)

// DefaultClockSkew is how far in the future a manifest time may be before it is refused.
const DefaultClockSkew = 10 * time.Minute

// Names of the plaintext files a restore works with, and of the lock that owns them.
const (
	restoreWorkPrefix  = ".restore-work-"
	restoreStagePrefix = ".restore-stage-"
	restoreLockName    = "restore.lock"
)

// Errors about the restore itself.
var (
	ErrRestoreRunning = errors.New("another restore is running on this data directory")
	ErrBackupChanged  = errors.New("the backup at the destination changed after it was picked: run the restore again")
)

// ErrFutureBackup means a manifest claims a time that has not happened yet.
var ErrFutureBackup = errors.New("backup claims a time in the future")

// binding travels inside the encrypted payload, so a manifest cannot be moved or re-dated.
type binding struct {
	Key       string    `json:"key"`
	CreatedAt time.Time `json:"created_at"`
}

func bindingOf(m Manifest) string {
	// ref: 5bcd9f43ae5c
	raw, _ := json.Marshal(binding{Key: m.Key, CreatedAt: m.CreatedAt})
	return string(raw)
}

// checkBinding compares the payload's own key and time with the manifest. Older payloads carry none.
func checkBinding(comment string, m Manifest) error {
	if comment == "" {
		return nil
	}
	var b binding
	if err := json.Unmarshal([]byte(comment), &b); err != nil || b.Key != m.Key || !b.CreatedAt.Equal(m.CreatedAt) {
		return fmt.Errorf("%w: the manifest key or time differs from the encrypted payload", ErrBadManifest)
	}
	return nil
}

// macPayload lists the signed fields explicitly, so later manifest fields do not break old signatures.
func macPayload(m Manifest) []byte {
	raw, _ := json.Marshal([]any{
		m.ManifestVersion, m.InstallID, m.InstanceID, m.Key, m.CreatedAt.UTC().Format(time.RFC3339Nano),
		m.SchemaVersion, m.SHA256, m.SizeBytes, m.PlainSHA256, m.PlainSizeBytes,
		m.Compression, m.Encryption, m.Bundle, m.IncludesAlerting, m.MasterKeyFP,
	})
	return raw
}

// originCheck verifies the manifest signature when the master key is at hand.
func originCheck(m Manifest, k *KeyCheck) (Check, bool, error) {
	unverified := func(why string) (Check, bool, error) {
		return Check{Name: "origin", OK: true, Detail: "warning: origin and time are unverified, " + why}, false, nil
	}
	switch {
	case k == nil || k.MAC == nil:
		return unverified("no master key is in place to check them")
	case m.MAC == "":
		return unverified("this backup carries no signature")
	case hmac.Equal([]byte(k.MAC(macPayload(m))), []byte(m.MAC)):
		return Check{Name: "origin", OK: true, Detail: "manifest signed by this master key"}, true, nil
	case m.MasterKeyFP == k.Fingerprint:
		return Check{}, false, fmt.Errorf("%w: the signature does not match, the manifest was altered", ErrBadManifest)
	}
	return unverified("they were signed under a different master key")
}

func isNotFound(err error) bool {
	var resp interface{ HTTPStatusCode() int }
	return errors.Is(err, objectstore.ErrObjectNotFound) || (errors.As(err, &resp) && resp.HTTPStatusCode() == http.StatusNotFound)
}

// SweepRestoreWork removes plaintext left in dir by a restore that was killed. It does
// nothing while another process holds the restore lock.
func SweepRestoreWork(dir string) {
	unlock, err := LockRestore(dir)
	if err != nil {
		return
	}
	defer unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), restoreWorkPrefix) || strings.HasPrefix(e.Name(), restoreStagePrefix) {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

// Origin reports whether m is signed by the master key k, as a check line to print.
func Origin(m Manifest, k *KeyCheck) (Check, bool, error) { return originCheck(m, k) }

// ManifestPin is the manifest the operator confirmed; a restore refuses any other.
type ManifestPin struct {
	SHA256    string
	CreatedAt time.Time
	MAC       string
}

// PinOf pins m.
func PinOf(m Manifest) *ManifestPin {
	return &ManifestPin{SHA256: m.SHA256, CreatedAt: m.CreatedAt, MAC: m.MAC}
}

func (p *ManifestPin) check(m Manifest) error {
	if p != nil && (p.SHA256 != m.SHA256 || !p.CreatedAt.Equal(m.CreatedAt) || p.MAC != m.MAC) {
		return ErrBackupChanged
	}
	return nil
}
