package hostbaseline

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	crontabPath = "etc/crontab"
	cronDropIn  = "etc/cron.d"
)

// collectCron hashes the system crontab and the cron.d files under root.
func collectCron(root string) store.NodeBaselineSection {
	// ref: 2018ff113c83
	names := []string{crontabPath}
	entries, err := os.ReadDir(filepath.Join(root, cronDropIn))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return store.NodeBaselineSection{}
	}
	for _, e := range entries {
		// Some cron builds run dotted names and others do not, so only hidden files are left out.
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, path.Join(cronDropIn, e.Name()))
		}
	}
	return hashSection(root, names)
}
