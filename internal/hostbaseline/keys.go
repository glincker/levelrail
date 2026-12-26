package hostbaseline

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"golang.org/x/crypto/ssh"

	"github.com/glincker/levelrail/internal/store"
)

const (
	maxKeyFileBytes = 1 << 20 // format limit: far above any real authorized_keys file
	maxKeyComment   = 64
	// keyFileIgnored marks a symlink, device or oversized file, which a user could plant to read or stall the collector.
	keyFileIgnored = "unsupported-file"
	// keyFileUnreadable marks a file that failed to read, so one user cannot hide everyone else's keys.
	keyFileUnreadable = "unreadable-file"
)

var keyFileNames = []string{".ssh/authorized_keys", ".ssh/authorized_keys2"}

type sshKey struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Comment     string `json:"comment,omitempty"`
	// Options is a hash, since a forced command can hold a secret.
	Options string `json:"options,omitempty"`
}

type sshKeys struct {
	Users map[string][]sshKey `json:"users"`
}

// collectSSHKeys fingerprints each account's authorized keys under root. Key material is never kept.
func collectSSHKeys(root string) store.NodeBaselineSection {
	// ref: c76b3740af43
	raw, err := os.ReadFile(filepath.Join(root, passwdPath)) // #nosec G304 -- fixed name under the given root
	if err != nil {
		return store.NodeBaselineSection{}
	}
	out := sshKeys{Users: map[string][]sshKey{}}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		if len(f) < 7 || f[0] == "" || strings.ContainsAny(f[0][:1], "#+-") || !path.IsAbs(f[5]) {
			continue
		}
		var keys []sshKey
		for _, name := range keyFileNames {
			// Clean against "/" first so a home holding ".." cannot leave root.
			found, err := readKeyFile(filepath.Join(root, path.Clean(f[5]), name))
			if err != nil {
				found = []sshKey{{Type: keyFileUnreadable}}
			}
			keys = append(keys, found...)
		}
		if len(keys) > 0 {
			// Sorted so reordering the file is not drift.
			slices.SortFunc(keys, func(a, b sshKey) int {
				return cmp.Or(cmp.Compare(a.Fingerprint, b.Fingerprint), cmp.Compare(a.Comment, b.Comment), cmp.Compare(a.Options, b.Options))
			})
			out.Users[f[0]] = keys
		}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return store.NodeBaselineSection{}
	}
	return store.NodeBaselineSection{Known: true, Data: data}
}

// readKeyFile returns nothing for an absent file and an error when the file cannot be read.
func readKeyFile(file string) ([]sshKey, error) {
	info, err := os.Lstat(file) //nolint:gosec // G703: home from passwd
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ignored := []sshKey{{Type: keyFileIgnored}}
	if !info.Mode().IsRegular() || info.Size() > maxKeyFileBytes {
		return ignored, nil
	}
	// Non-blocking, so a FIFO swapped in after the check cannot stall the open.
	f, err := os.OpenFile(file, os.O_RDONLY|syscall.O_NONBLOCK, 0) // #nosec G304 G703 -- home from passwd, checked above
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) {
		return ignored, nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxKeyFileBytes))
	if err != nil {
		return nil, err
	}
	var keys []sshKey
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// sshd skips lines it cannot parse, so they grant nothing.
		pub, comment, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			continue
		}
		keys = append(keys, sshKey{Type: pub.Type(), Fingerprint: ssh.FingerprintSHA256(pub), Comment: trimComment(comment), Options: hashOptions(options)})
	}
	return keys, nil
}

func hashOptions(options []string) string {
	if len(options) == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join(options, ",")))
	return hex.EncodeToString(sum[:])
}

func trimComment(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	if r := []rune(s); len(r) > maxKeyComment {
		return string(r[:maxKeyComment])
	}
	return s
}
