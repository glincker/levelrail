package hostbaseline

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

const (
	passwdPath    = "etc/passwd"
	groupPath     = "etc/group"
	sudoersPath   = "etc/sudoers"
	sudoersDropIn = "etc/sudoers.d"
)

type accounts struct {
	Users  []string          `json:"users"`
	Groups []string          `json:"groups"`
	Files  map[string]string `json:"files"`
	// IDs is uid:gid by user, Members is gid:members by group.
	IDs     map[string]string `json:"ids"`
	Members map[string]string `json:"members"`
}

// collectAccounts records users with their ids, groups with their members and hashes of the sudoers files under root. It never reads shadow.
func collectAccounts(root string) store.NodeBaselineSection {
	// ref: 8cc7ef843e1f
	ids, err := accountEntries(filepath.Join(root, passwdPath), func(f []string) string { return f[2] + ":" + f[3] })
	if err != nil {
		return store.NodeBaselineSection{}
	}
	members, err := accountEntries(filepath.Join(root, groupPath), func(f []string) string {
		names := strings.Split(f[3], ",")
		slices.Sort(names)
		return f[2] + ":" + strings.Join(names, ",")
	})
	if err != nil {
		return store.NodeBaselineSection{}
	}
	sudoers := []string{sudoersPath}
	entries, err := os.ReadDir(filepath.Join(root, sudoersDropIn))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return store.NodeBaselineSection{}
	}
	for _, e := range entries {
		// sudo skips names holding a dot or ending in a tilde.
		if !strings.Contains(e.Name(), ".") && !strings.HasSuffix(e.Name(), "~") {
			sudoers = append(sudoers, path.Join(sudoersDropIn, e.Name()))
		}
	}
	hashed := hashSection(root, sudoers)
	var files configFiles
	if !hashed.Known || json.Unmarshal(hashed.Data, &files) != nil {
		return store.NodeBaselineSection{}
	}
	data, err := json.Marshal(accounts{Users: slices.Sorted(maps.Keys(ids)), Groups: slices.Sorted(maps.Keys(members)),
		Files: files.Files, IDs: ids, Members: members})
	if err != nil {
		return store.NodeBaselineSection{}
	}
	return store.NodeBaselineSection{Known: true, Data: data}
}

// accountEntries maps the name on each passwd or group line to facts of its fields. The password field is never passed on.
func accountEntries(file string, facts func(fields []string) string) (map[string]string, error) {
	raw, err := os.ReadFile(file) // #nosec G304 -- fixed names under the given root
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Split(strings.TrimSpace(line), ":")
		// NIS "+" and "-" entries and comments are not accounts.
		if len(f) < 2 || f[0] == "" || strings.ContainsAny(f[0][:1], "#+-") {
			continue
		}
		name := f[0]
		for len(f) < 4 {
			f = append(f, "")
		}
		f[1] = ""
		v := facts(f)
		// A name listed twice keeps both, so a second entry cannot hide behind the first.
		if first, dup := out[name]; dup {
			v = first + ";" + v
		}
		out[name] = v
	}
	return out, nil
}
