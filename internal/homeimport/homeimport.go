// Package homeimport reads CasaOS and Umbrel app folders and builds a dry run
// report of what moving each app in would create. It only reads the folder and
// never executes anything it finds there (exports.sh is parsed as text).
package homeimport

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Kind is the platform an app folder comes from.
type Kind string

// Supported source platforms.
const (
	CasaOS Kind = "casaos"
	Umbrel Kind = "umbrel"
)

// Env names that bound the scan and widen the allowed data locations.
const (
	EnvMaxFileBytes = "APP_HOMEIMPORT_MAX_FILE_BYTES"
	EnvMaxApps      = "APP_HOMEIMPORT_MAX_APPS"
	EnvDataRoots    = "APP_HOMEIMPORT_DATA_ROOTS"

	defaultMaxFileBytes = 512 << 10
	defaultMaxApps      = 200
)

// ErrRefused marks a folder or file the scan will not read.
var ErrRefused = errors.New("homeimport: folder refused")

// Warning is something the operator must read before applying. A blocker
// stops the app from being applied at all.
type Warning struct {
	Code    string `json:"code"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
	Blocker bool   `json:"blocker,omitempty"`
}

// PortReport is one published or exposed port.
type PortReport struct {
	Host      int    `json:"host,omitempty"`
	Container int    `json:"container"`
	Protocol  string `json:"protocol"`
}

// VolumeReport is one data mount. Attach is false when the mount is dropped
// from the compose that would be applied; Reason says why.
type VolumeReport struct {
	Kind     string `json:"kind"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"read_only,omitempty"`
	Attach   bool   `json:"attach"`
	Exists   bool   `json:"exists"`
	// NeedsRoot marks a host folder bind, which only a root token can apply.
	NeedsRoot bool   `json:"needs_root,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// EnvReport is one environment variable. Secret values are never carried.
type EnvReport struct {
	Name   string `json:"name"`
	Value  string `json:"value,omitempty"`
	Secret bool   `json:"secret"`
}

// ServiceReport is one compose service of an app.
type ServiceReport struct {
	Name    string         `json:"name"`
	Image   string         `json:"image,omitempty"`
	Ports   []PortReport   `json:"ports"`
	Volumes []VolumeReport `json:"volumes"`
	Env     []EnvReport    `json:"env"`
}

// AppReport is the dry run for one app folder.
type AppReport struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Dir         string          `json:"dir"`
	Image       string          `json:"image,omitempty"`
	MainService string          `json:"main_service,omitempty"`
	WebPort     int             `json:"web_port,omitempty"`
	Services    []ServiceReport `json:"services"`
	Warnings    []Warning       `json:"warnings"`
	// Missing lists variables the source set at runtime that have no value yet.
	Missing []string `json:"missing"`
	Blocked bool     `json:"blocked"`
	// NeedsRoot is true when applying binds a host folder.
	NeedsRoot bool `json:"needs_root,omitempty"`

	body []byte
}

// ComposeYAML is the normalized compose document an apply would deploy. It
// can hold env values, so it is never part of the JSON report.
func (a AppReport) ComposeYAML() []byte { return a.body }

// Report is the whole dry run for one folder.
type Report struct {
	Kind      Kind        `json:"kind"`
	Root      string      `json:"root"`
	Apps      []AppReport `json:"apps"`
	Notes     []Warning   `json:"notes"`
	Truncated bool        `json:"truncated"`
}

// Options tune one plan. Env values satisfy variables the source set itself.
type Options struct {
	Env          map[string]string
	DataRoots    []string
	MaxFileBytes int64
	MaxApps      int
}

// OptionsFromEnv reads the operator's bounds and extra data roots.
func OptionsFromEnv() Options {
	// ref: 8e7b84e18b90
	var o Options
	if n, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(EnvMaxFileBytes)), 10, 64); err == nil && n > 0 {
		o.MaxFileBytes = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(EnvMaxApps))); err == nil && n > 0 {
		o.MaxApps = n
	}
	for _, r := range strings.Split(os.Getenv(EnvDataRoots), ":") {
		if r = strings.TrimSpace(r); filepath.IsAbs(r) && r != "/" {
			o.DataRoots = append(o.DataRoots, filepath.Clean(r))
		}
	}
	return o
}

func (o Options) withDefaults() Options {
	if o.MaxFileBytes <= 0 {
		o.MaxFileBytes = defaultMaxFileBytes
	}
	if o.MaxApps <= 0 {
		o.MaxApps = defaultMaxApps
	}
	return o
}

// Plan reads folder (one app folder, or a folder of app folders) and returns
// the dry run. Nothing is created or changed.
func Plan(kind Kind, folder string, opt Options) (Report, error) {
	if kind != CasaOS && kind != Umbrel {
		return Report{}, fmt.Errorf("homeimport: unknown source %q", kind)
	}
	opt = opt.withDefaults()
	root, err := resolveFolder(folder)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Kind: kind, Root: root, Apps: []AppReport{}, Notes: []Warning{}}
	dirs, notes, truncated := findAppDirs(root, opt.MaxApps)
	if len(dirs) == 0 && kind == Umbrel {
		if sub, serr := resolveFolder(filepath.Join(root, "app-data")); serr == nil {
			root = sub
			rep.Root = sub
			dirs, notes, truncated = findAppDirs(root, opt.MaxApps)
		}
	}
	notes = append(notes, Warning{Code: "folder_not_mounted", Message: "the folder is only read for app manifests and is never used as a mount source; only mounts in the compose files are checked"})
	rep.Notes, rep.Truncated = notes, truncated
	if len(dirs) == 0 {
		return rep, fmt.Errorf("%w: no docker-compose.yml found under the folder", ErrRefused)
	}
	shared := map[string]map[string]string{}
	if kind == Umbrel {
		shared = readAllExports(root, dirs, opt)
	}
	used := map[string]bool{}
	for _, dir := range dirs {
		w := newWork(kind, root, dir, opt)
		w.shared = shared
		app := w.build()
		app.Name = uniqueName(app.Name, used)
		rep.Apps = append(rep.Apps, app)
	}
	sort.Slice(rep.Apps, func(i, j int) bool { return rep.Apps[i].Dir < rep.Apps[j].Dir })
	return rep, nil
}

func resolveFolder(folder string) (string, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrRefused, err.Error())
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("%w: the folder does not exist or cannot be read", ErrRefused)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: the path is not a folder", ErrRefused)
	}
	return resolved, nil
}

var composeNames = []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"}

func composeIn(dir string) string {
	for _, n := range composeNames {
		if fi, err := os.Lstat(filepath.Join(dir, n)); err == nil && !fi.IsDir() {
			return n
		}
	}
	return ""
}

// findAppDirs lists app folders at the root or one level below it. A folder
// that resolves outside root is reported and skipped.
func findAppDirs(root string, maxApps int) (dirs []string, notes []Warning, truncated bool) {
	notes = []Warning{}
	if composeIn(root) != "" {
		return []string{root}, notes, false
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, notes, false
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || (!e.IsDir() && e.Type()&fs.ModeSymlink == 0) {
			continue
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(root, e.Name()))
		if err != nil {
			continue
		}
		if !within(root, resolved) {
			notes = append(notes, Warning{Code: "outside_folder", Subject: e.Name(), Message: e.Name() + " points outside the folder and was not read"})
			continue
		}
		if composeIn(resolved) == "" {
			continue
		}
		if len(dirs) >= maxApps {
			return dirs, notes, true
		}
		dirs = append(dirs, resolved)
	}
	return dirs, notes, false
}

func within(root, path string) bool {
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, "/")+"/")
}

// readInside reads a regular file whose resolved location is inside root.
func readInside(root, path string, maxBytes int64) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if !within(root, resolved) {
		return nil, fmt.Errorf("%w: %s points outside the folder", ErrRefused, filepath.Base(path))
	}
	f, err := os.Open(resolved) //nolint:gosec // resolved and checked against root above
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if fi, serr := f.Stat(); serr != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s is not a regular file", ErrRefused, filepath.Base(path))
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: %s is larger than %s allows", ErrRefused, filepath.Base(path), EnvMaxFileBytes)
	}
	return data, nil
}

var nonNameRe = regexp.MustCompile(`[^a-z0-9-]+`)

// uniqueName makes a valid, unused app name from an id.
func uniqueName(name string, used map[string]bool) string {
	n := name
	for i := 2; used[n]; i++ {
		n = fmt.Sprintf("%s-%d", name, i)
	}
	used[n] = true
	return n
}

func sanitizeName(s string) string {
	s = strings.Trim(nonNameRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		s = "imported"
	}
	if s[0] < 'a' || s[0] > 'z' {
		s = "app-" + s
	}
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	return s
}
