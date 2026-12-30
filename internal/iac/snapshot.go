package iac

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Resource level operations between two snapshots.
const (
	DiffAdded   = "added"
	DiffChanged = "changed"
	DiffRemoved = "removed"
)

// ResourceRef names one exported document. Scoped kinds are "scope/name".
type ResourceRef struct {
	Kind Kind   `json:"kind"`
	Name string `json:"name"`
}

// ResourceDiff is one resource that differs between two snapshots.
type ResourceDiff struct {
	Op     string        `json:"op"`
	Kind   Kind          `json:"kind"`
	Name   string        `json:"name"`
	Fields []FieldChange `json:"fields,omitempty"`
}

type snapshotDoc struct {
	Version  int            `yaml:"version"`
	Kind     Kind           `yaml:"kind"`
	Metadata outMeta        `yaml:"metadata"`
	Spec     map[string]any `yaml:"spec,omitempty"`
}

func parseSnapshotFile(f ExportFile) (snapshotDoc, ResourceRef, error) {
	// ref: a94304650410
	var d snapshotDoc
	if err := yaml.Unmarshal([]byte(f.Content), &d); err != nil {
		return d, ResourceRef{}, fmt.Errorf("read %s: %w", f.Name, err)
	}
	ref := ResourceRef{Kind: d.Kind, Name: d.Metadata.Name}
	// A domain name is unique on its own, other app or project scoped names are not.
	if app, ok := d.Spec["app"].(string); ok && d.Kind != KindDomain {
		ref.Name = app + "/" + ref.Name
	} else if p, ok := d.Spec["project"].(string); ok && d.Kind == KindEnvironment {
		ref.Name = p + "/" + ref.Name
	}
	return d, ref, nil
}

func indexSnapshot(files []ExportFile) (map[ResourceRef]snapshotDoc, error) {
	out := make(map[ResourceRef]snapshotDoc, len(files))
	for _, f := range files {
		d, ref, err := parseSnapshotFile(f)
		if err != nil {
			return nil, err
		}
		out[ref] = d
	}
	return out, nil
}

func sortRefs(refs []ResourceRef) {
	sort.Slice(refs, func(i, j int) bool {
		if a, b := kindRank(refs[i].Kind), kindRank(refs[j].Kind); a != b {
			return a < b
		}
		return refs[i].Name < refs[j].Name
	})
}

// DiffFiles compares two exports resource by resource. Kinds in skip are left
// out, so something that could not be read never shows as added or removed.
func DiffFiles(from, to []ExportFile, skip map[Kind]bool) ([]ResourceDiff, error) {
	a, err := indexSnapshot(from)
	if err != nil {
		return nil, err
	}
	b, err := indexSnapshot(to)
	if err != nil {
		return nil, err
	}
	var refs []ResourceRef
	for r := range a {
		refs = append(refs, r)
	}
	for r := range b {
		if _, ok := a[r]; !ok {
			refs = append(refs, r)
		}
	}
	sortRefs(refs)
	out := []ResourceDiff{}
	for _, r := range refs {
		if skip[r.Kind] {
			continue
		}
		old, was := a[r]
		cur, is := b[r]
		oldF, curF := flattenFields(old.Spec, nil), flattenFields(cur.Spec, nil)
		d := ResourceDiff{Op: DiffChanged, Kind: r.Kind, Name: r.Name}
		switch {
		case !was:
			d.Op = DiffAdded
		case !is:
			d.Op = DiffRemoved
		}
		paths := sortedKeys(oldF)
		for _, p := range sortedKeys(curF) {
			if _, ok := oldF[p]; !ok {
				paths = append(paths, p)
			}
		}
		sort.Strings(paths)
		for _, p := range paths {
			o, inOld := oldF[p]
			n, inNew := curF[p]
			switch {
			case !inOld:
				d.Fields = append(d.Fields, valueChange(p, OpAdd, "", n))
			case !inNew:
				d.Fields = append(d.Fields, valueChange(p, OpRemove, o, ""))
			case o != n:
				d.Fields = append(d.Fields, valueChange(p, OpChange, o, n))
			}
		}
		if d.Op != DiffChanged || len(d.Fields) > 0 {
			out = append(out, d)
		}
	}
	return out, nil
}

// SnapshotRefs lists the resources in an export.
func SnapshotRefs(files []ExportFile) ([]ResourceRef, error) {
	m, err := indexSnapshot(files)
	if err != nil {
		return nil, err
	}
	out := make([]ResourceRef, 0, len(m))
	for r := range m {
		out = append(out, r)
	}
	sortRefs(out)
	return out, nil
}

// SelectFiles returns the files of the wanted resources, all when none is named,
// and the wanted resources the export does not hold.
func SelectFiles(files []ExportFile, want []ResourceRef) (sel []ExportFile, missing []ResourceRef, err error) {
	if len(want) == 0 {
		return files, nil, nil
	}
	left := map[ResourceRef]bool{}
	for _, r := range want {
		left[r] = true
	}
	for _, f := range files {
		_, ref, perr := parseSnapshotFile(f)
		if perr != nil {
			return nil, nil, perr
		}
		if left[ref] {
			sel = append(sel, f)
			delete(left, ref)
		}
	}
	for r := range left {
		missing = append(missing, r)
	}
	sortRefs(missing)
	return sel, missing, nil
}

var envPlaceholder = regexp.MustCompile(`^\$\{\{ env\.[^}]+ \}\}$`)

// stripEnv removes placeholder entries from every env map under v and returns their keys.
func stripEnv(v any) (keys []string) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			env, ok := child.(map[string]any)
			if k != "env" || !ok {
				keys = append(keys, stripEnv(child)...)
				continue
			}
			for name, val := range env {
				if s, ok := val.(string); ok && envPlaceholder.MatchString(s) {
					keys = append(keys, name)
					delete(env, name)
				}
			}
			if len(env) == 0 {
				delete(t, k)
			}
		}
	case []any:
		for _, child := range t {
			keys = append(keys, stripEnv(child)...)
		}
	}
	return keys
}

// StripEnvPlaceholders drops the env entries a snapshot holds no value for, so
// applying the files never writes env. A file without any is returned as is.
func StripEnvPlaceholders(files []ExportFile) ([]ExportFile, error) {
	out := make([]ExportFile, 0, len(files))
	for _, f := range files {
		d, _, err := parseSnapshotFile(f)
		if err != nil {
			return nil, err
		}
		if len(stripEnv(d.Spec)) > 0 {
			raw, err := yaml.Marshal(d)
			if err != nil {
				return nil, fmt.Errorf("write %s: %w", f.Name, err)
			}
			f.Content = string(raw)
		}
		out = append(out, f)
	}
	return out, nil
}

// MissingEnv lists the env keys each wanted resource had that current no longer holds.
func MissingEnv(wanted, current []ExportFile) (map[ResourceRef][]string, error) {
	have, err := indexSnapshot(current)
	if err != nil {
		return nil, err
	}
	out := map[ResourceRef][]string{}
	for _, f := range wanted {
		d, ref, err := parseSnapshotFile(f)
		if err != nil {
			return nil, err
		}
		var live []string
		if cur, ok := have[ref]; ok {
			live = stripEnv(cur.Spec)
		}
		for _, k := range stripEnv(d.Spec) {
			if !slices.Contains(live, k) {
				out[ref] = append(out[ref], k)
			}
		}
		sort.Strings(out[ref])
		if len(out[ref]) == 0 {
			delete(out, ref)
		}
	}
	return out, nil
}

// FilesHash identifies a state: the documents plus what could not be read.
func FilesHash(files []ExportFile, unreadable []Kind) string {
	h := sha256.New()
	for _, f := range files {
		_, _ = fmt.Fprintf(h, "%d:%s%d:%s", len(f.Name), f.Name, len(f.Content), f.Content)
	}
	for _, k := range unreadable {
		_, _ = fmt.Fprintf(h, "-%s", k)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// PackFiles is the stored form of an export: gzip over its JSON.
func PackFiles(files []ExportFile) ([]byte, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(files); err != nil {
		return nil, fmt.Errorf("pack snapshot: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("pack snapshot: %w", err)
	}
	return buf.Bytes(), nil
}

// UnpackFiles reverses PackFiles.
func UnpackFiles(raw []byte) ([]ExportFile, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("unpack snapshot: %w", err)
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("unpack snapshot: %w", err)
	}
	var out []ExportFile
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("unpack snapshot: %w", err)
	}
	return out, nil
}

// listedKinds maps each list an export reads to the kinds that come from it.
var listedKinds = map[string][]Kind{
	"/api/v1/projects":              {KindProject, KindEnvironment},
	"/api/v1/tags":                  {KindTag},
	"/api/v1/databases":             {KindDatabase},
	"/api/v1/apps":                  {KindApp, KindDomain, KindLogDrain},
	"/api/v1/notification-channels": {KindNotificationChannel},
	backupTargetsPath:               {KindBackupTarget},
	dnsZonesPath:                    {KindDNSZone},
	monitorsPath:                    {KindMonitor},
	exportDestinationsPath:          {KindExportDestination},
}

// ReadError is the read that made an export partial.
type ReadError struct {
	Path string
	Err  error
}

func (e *ReadError) Error() string { return "read " + e.Path + ": " + e.Err.Error() }

func (e *ReadError) Unwrap() error { return e.Err }

// Short names the read and its status, never the response body.
func (e *ReadError) Short() string {
	var se *StatusError
	if errors.As(e.Err, &se) {
		return fmt.Sprintf("reading %s answered %d", e.Path, se.Status)
	}
	return "reading " + e.Path + " failed"
}

// TrackedDoer notes, while an export runs, which kinds its credential could not
// read and whether a read failed for any other reason.
type TrackedDoer struct {
	Doer Doer

	mu         sync.Mutex
	unreadable map[Kind]bool
	denied     map[Kind]bool
	failed     error
}

// Do forwards to the wrapped Doer and records what a failed read means.
func (t *TrackedDoer) Do(ctx context.Context, method, path string, body, out any) error {
	err := t.Doer.Do(ctx, method, path, body, out)
	if err != nil && method == http.MethodGet {
		t.note(path, err)
	}
	return err
}

func (t *TrackedDoer) note(path string, err error) {
	path, _, _ = strings.Cut(path, "?")
	kinds := listedKinds[path]
	if name, ok := strings.CutPrefix(path, "/api/v1/apps/"); ok && !strings.Contains(name, "/") && IsDenied(err) {
		kinds = listedKinds["/api/v1/apps"]
	}
	if strings.HasPrefix(path, "/api/v1/projects/") && strings.HasSuffix(path, "/environments") {
		kinds = []Kind{KindEnvironment}
	}
	var se *StatusError
	broken := !errors.As(err, &se) || se.Status == http.StatusTooManyRequests ||
		(se.Status >= http.StatusInternalServerError && se.Status != http.StatusNotImplemented)
	t.mu.Lock()
	defer t.mu.Unlock()
	if broken {
		t.failed = &ReadError{Path: path, Err: err}
		return
	}
	switch se.Status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusNotImplemented:
		if t.unreadable == nil {
			t.unreadable, t.denied = map[Kind]bool{}, map[Kind]bool{}
		}
		for _, k := range kinds {
			t.unreadable[k] = true
			if IsDenied(err) {
				t.denied[k] = true
			}
		}
	}
}

// Result returns the kinds that could not be read, those among them that were
// refused, and the failure that makes the export partial.
func (t *TrackedDoer) Result() (unreadable, denied []Kind, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	unreadable = []Kind{}
	for _, k := range Kinds {
		if t.unreadable[k] {
			unreadable = append(unreadable, k)
		}
		if t.denied[k] {
			denied = append(denied, k)
		}
	}
	return unreadable, denied, t.failed
}
