package proxyrepo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/deploy/secretscan"
)

// File is one regular file, named relative to the configured path.
type File struct {
	Name string
	Body []byte
}

// TreeLimits caps what one release may hold.
type TreeLimits struct {
	MaxFiles int
	MaxBytes int64
}

// TreeError is a repository content problem that rejects the release.
type TreeError struct {
	File    string
	Message string
}

func (e *TreeError) Error() string { return e.File + ": " + e.Message }

// LoadTree reads sub inside the checkout at root. Symlinks, special files,
// paths leaving the checkout and oversized trees are refused. Nothing is run.
func LoadTree(root, sub string, lim TreeLimits) ([]File, error) {
	// ref: d017ce693acb
	if sub != "" && !filepath.IsLocal(sub) {
		return nil, &TreeError{File: sub, Message: "path leaves the repository"}
	}
	base := root
	single := ""
	// Every component is checked, so a linked parent directory cannot redirect the read.
	parts := []string{}
	if sub != "" {
		parts = strings.Split(filepath.ToSlash(sub), "/")
	}
	for i, part := range parts {
		base = filepath.Join(base, part)
		info, err := os.Lstat(base)
		if err != nil {
			return nil, &TreeError{File: sub, Message: "path is not in the repository"}
		}
		switch {
		case info.Mode()&fs.ModeSymlink != 0:
			return nil, &TreeError{File: strings.Join(parts[:i+1], "/"), Message: "symbolic links are not allowed"}
		case info.Mode().IsRegular() && i == len(parts)-1:
			single = part
		case !info.IsDir():
			return nil, &TreeError{File: sub, Message: "path is not a file or directory"}
		}
	}
	var files []File
	var total int64
	add := func(p, name string) error {
		if len(files) >= lim.MaxFiles {
			return &TreeError{File: name, Message: fmt.Sprintf("more than %d files", lim.MaxFiles)}
		}
		body, err := readCapped(p, lim.MaxBytes-total)
		if err != nil {
			return &TreeError{File: name, Message: fmt.Sprintf("files are larger than %d KB together", lim.MaxBytes/1024)}
		}
		total += int64(len(body))
		files = append(files, File{Name: name, Body: body})
		return nil
	}
	if single != "" {
		if err := add(base, single); err != nil {
			return nil, err
		}
		return files, nil
	}
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if !d.Type().IsRegular() {
			return &TreeError{File: name, Message: "symbolic links and special files are not allowed"}
		}
		if name == ".git" {
			return nil
		}
		return add(p, name)
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name < files[j].Name })
	return files, nil
}

func readCapped(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p) //nolint:gosec // p was checked component by component inside the checkout
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("over limit")
	}
	return b, nil
}

// TreeHash identifies the exact content that was checked.
func TreeHash(files []File) string {
	h := sha256.New()
	for _, f := range files {
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", f.Name, len(f.Body))
		_, _ = h.Write(f.Body)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ScanSecrets reports committed credentials by file and line, never by value.
func ScanSecrets(files []File) []Finding {
	var out []Finding
	lim := secretscan.DefaultLimits()
	for _, f := range files {
		for _, s := range secretscan.ScanText(f.Name, f.Body, lim).Findings {
			out = append(out, Finding{File: s.Path, Line: s.Line, Message: "looks like a committed secret (" + s.RuleID + "); remove it and rotate it"})
		}
		if len(out) >= lim.MaxFindings {
			break
		}
	}
	return out
}
