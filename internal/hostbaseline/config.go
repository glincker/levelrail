// Package hostbaseline collects the facts a server's drift baseline is made of. It records
// file names and hashes only, never file contents or key material.
package hostbaseline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	sshdConfigPath   = "etc/ssh/sshd_config"
	sshdDropInDir    = "etc/ssh/sshd_config.d"
	dockerDaemonPath = "etc/docker/daemon.json"
)

// configFiles maps a path relative to the filesystem root to the hash of its contents.
type configFiles struct {
	Files map[string]string `json:"files"`
}

// collectSSHD hashes sshd_config and its drop-ins found under root.
func collectSSHD(root string) store.NodeBaselineSection {
	// ref: cc0dec02cd24
	names := []string{sshdConfigPath}
	entries, err := os.ReadDir(filepath.Join(root, sshdDropInDir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return store.NodeBaselineSection{}
	}
	for _, e := range entries {
		// sshd only includes *.conf, so editor backups are not configuration.
		if strings.HasSuffix(e.Name(), ".conf") {
			names = append(names, path.Join(sshdDropInDir, e.Name()))
		}
	}
	return hashSection(root, names)
}

// collectDockerDaemon hashes daemon.json found under root.
func collectDockerDaemon(root string) store.NodeBaselineSection {
	return hashSection(root, []string{dockerDaemonPath})
}

// hashSection leaves an absent file out, but any other read failure makes the section unknown.
func hashSection(root string, names []string) store.NodeBaselineSection {
	out := configFiles{Files: map[string]string{}}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(root, name)) // #nosec G304 -- fixed names under the given root
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return store.NodeBaselineSection{}
		}
		sum := sha256.Sum256(raw)
		out.Files[name] = hex.EncodeToString(sum[:])
	}
	data, err := json.Marshal(out)
	if err != nil {
		return store.NodeBaselineSection{}
	}
	return store.NodeBaselineSection{Known: true, Data: data}
}
