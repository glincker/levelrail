// Package lockcheck finds lock files written on a Mac that cannot install on a Linux server.
package lockcheck

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Finding is one lock file that names only macOS builds.
type Finding struct {
	File    string
	Message string
}

const (
	gemLock = "Gemfile.lock"
	npmLock = "package-lock.json"
)

// Check reads the lock files among files (relative, slash separated). It stays silent about a file
// that is larger than maxBytes or cannot be read clearly.
func Check(root string, files []string, maxBytes int64) []Finding {
	// ref: 052b02646ca1
	var out []Finding
	for _, name := range files {
		base := path.Base(name)
		if (base != gemLock && base != npmLock) || strings.Contains("/"+name, "/node_modules/") {
			continue
		}
		data, ok := read(filepath.Join(root, filepath.FromSlash(name)), maxBytes)
		if !ok {
			continue
		}
		var msg string
		if base == gemLock {
			msg = gemAdvice(data)
		} else {
			msg = npmAdvice(data)
		}
		if msg != "" {
			out = append(out, Finding{File: name, Message: msg})
		}
	}
	return out
}

func read(file string, maxBytes int64) ([]byte, bool) {
	f, err := os.Open(file) //nolint:gosec // a file of the folder being uploaded
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	return data, err == nil && int64(len(data)) <= maxBytes
}

func gemAdvice(data []byte) string {
	s := bufio.NewScanner(bytes.NewReader(data))
	in, seen := false, 0
	for s.Scan() {
		line := s.Text()
		switch {
		case line == "PLATFORMS":
			in = true
		case in && strings.HasPrefix(line, " "):
			if !strings.Contains(line, "darwin") {
				return ""
			}
			seen++
		case in:
			in = false
		}
	}
	if seen == 0 {
		return ""
	}
	return "lists only macOS platforms. Run `bundle lock --add-platform x86_64-linux` (aarch64-linux for an ARM server) and commit it."
}

// npmAdvice looks for a package whose Linux builds are all missing while a macOS one is locked.
func npmAdvice(data []byte) string {
	var lock struct {
		Packages map[string]struct {
			Optional map[string]string `json:"optionalDependencies"`
		} `json:"packages"`
	}
	if json.Unmarshal(data, &lock) != nil {
		return ""
	}
	installed := map[string]bool{}
	for key := range lock.Packages {
		if i := strings.LastIndex(key, "node_modules/"); i >= 0 {
			installed[key[i+len("node_modules/"):]] = true
		}
	}
	var broken []string
	for key, p := range lock.Packages {
		linux, haveLinux, haveMac := false, false, false
		for name := range p.Optional {
			switch {
			case strings.Contains(name, "linux"):
				linux = true
				haveLinux = haveLinux || installed[name]
			case strings.Contains(name, "darwin"):
				haveMac = haveMac || installed[name]
			}
		}
		if linux && haveMac && !haveLinux {
			broken = append(broken, strings.TrimPrefix(key, "node_modules/"))
		}
	}
	if len(broken) == 0 {
		return ""
	}
	slices.Sort(broken)
	return "has only the macOS build of " + strings.Join(broken, ", ") + ". Delete node_modules and package-lock.json, run `npm install` and commit the new file."
}
