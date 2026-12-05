package platformimport

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// GapField is one difference between a recorded reply and what the importer reads.
type GapField struct {
	Path     string `json:"path"`
	Type     string `json:"type,omitempty"`
	Expected string `json:"expected,omitempty"`
}

// RouteGap compares one recorded route with the type the importer decodes it into.
type RouteGap struct {
	Route    string     `json:"route"`
	Samples  int        `json:"samples"`
	Failed   []int      `json:"failed_statuses,omitempty"`
	Ignored  []GapField `json:"ignored"`
	Missing  []GapField `json:"missing"`
	Mismatch []GapField `json:"unexpected_type"`
}

// GapReport is the comparison of a whole recording.
type GapReport struct {
	Platform Platform   `json:"platform"`
	Routes   []RouteGap `json:"routes"`
	// NotRecorded are routes the importer can read that the recording holds nothing for.
	NotRecorded []string `json:"not_recorded"`
}

type gapWalk struct {
	ignored, mismatch map[string]GapField
	// expected and present are keyed by field path, filled for every object the importer reads.
	expected map[string]string
	present  map[string]bool
}

func expectedKind(t reflect.Type) string {
	// ref: eabbc7c9c4d8
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "bool"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "number"
	case reflect.Float32, reflect.Float64:
		return "float"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Map, reflect.Struct:
		return "object"
	default:
		return ""
	}
}

func (w *gapWalk) walk(v any, t reflect.Type, path string) {
	t = shapeType(t)
	got := jsonKind(v)
	if t == nil || got == "null" {
		return
	}
	want := expectedKind(t)
	if want != "" && want != got && (want != "float" || got != "number") {
		w.mismatch[path+" "+got] = GapField{Path: path, Type: got, Expected: want}
		return
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			w.walk(e, t.Elem(), path+"[]")
		}
	case map[string]any:
		if t.Kind() == reflect.Map {
			for _, e := range x {
				w.walk(e, t.Elem(), path+".*")
			}
			return
		}
		fields := jsonFields(t)
		for name, ft := range fields {
			kind := ""
			if st := shapeType(ft); st != nil {
				kind = expectedKind(st)
			}
			w.expected[path+"."+name] = kind
		}
		for k, e := range x {
			name, ft, ok := lookupField(fields, k)
			if !ok {
				// A hand edited recording must not put terminal escapes into the report.
				shown := k
				if !fieldNameRe.MatchString(k) {
					shown = strconv.Quote(k)
				}
				w.ignored[path+"."+shown+" "+jsonKind(e)] = GapField{Path: path + "." + shown, Type: jsonKind(e)}
				continue
			}
			w.present[path+"."+name] = true
			w.walk(e, ft, path+"."+name)
		}
	}
}

func sortedFields(m map[string]GapField) []GapField {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]GapField, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func readRecordFile(path string, v any) error {
	f, err := os.Open(path) //nolint:gosec // operator-chosen recording directory
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("%s exceeds %d bytes", path, maxResponseBytes)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

// Gaps compares the fixtures in dir with what this build of the importer reads.
func Gaps(dir string) (*GapReport, error) {
	var man RecordManifest
	if err := readRecordFile(filepath.Join(dir, recordManifest), &man); err != nil {
		return nil, err
	}
	routes := recordRoutes(man.Platform)
	if routes == nil {
		return nil, errors.New("the recording names a platform this build cannot compare")
	}
	rep := &GapReport{Platform: man.Platform, Routes: []RouteGap{}, NotRecorded: []string{}}
	seen := map[string]bool{}
	for _, name := range man.Files {
		if name != filepath.Base(name) {
			return nil, fmt.Errorf("manifest file name %q is not a plain file name", name)
		}
		var f Fixture
		if err := readRecordFile(filepath.Join(dir, name), &f); err != nil {
			return nil, err
		}
		var rt *recordRoute
		for i := range routes {
			if routes[i].pattern == f.Route {
				rt = &routes[i]
			}
		}
		if rt == nil {
			return nil, fmt.Errorf("%s records a route this build does not read: %q", name, f.Route)
		}
		seen[f.Route] = true
		w := &gapWalk{ignored: map[string]GapField{}, mismatch: map[string]GapField{}, expected: map[string]string{}, present: map[string]bool{}}
		for _, s := range f.Samples {
			w.walk(s, rt.typ, "$")
		}
		missing := map[string]GapField{}
		for p, kind := range w.expected {
			if !w.present[p] {
				missing[p] = GapField{Path: p, Expected: kind}
			}
		}
		g := RouteGap{Route: f.Route, Samples: len(f.Samples), Ignored: sortedFields(w.ignored), Missing: sortedFields(missing), Mismatch: sortedFields(w.mismatch)}
		for _, s := range f.Statuses {
			if s < 200 || s > 299 {
				g.Failed = append(g.Failed, s)
			}
		}
		rep.Routes = append(rep.Routes, g)
	}
	for _, r := range routes {
		if !seen[r.pattern] {
			rep.NotRecorded = append(rep.NotRecorded, r.pattern)
		}
	}
	return rep, nil
}

// Text renders the report for a terminal.
func (r *GapReport) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Gap report for %s\n", r.Platform)
	for _, g := range r.Routes {
		fmt.Fprintf(&b, "\n%s (%d samples)\n", g.Route, g.Samples)
		if len(g.Failed) > 0 {
			fmt.Fprintf(&b, "  failed replies: HTTP %v\n", g.Failed)
		}
		if g.Samples == 0 {
			b.WriteString("  nothing to compare\n")
			continue
		}
		for _, f := range g.Mismatch {
			fmt.Fprintf(&b, "  unexpected type  %s: got %s, importer expects %s\n", f.Path, f.Type, f.Expected)
		}
		for _, f := range g.Missing {
			fmt.Fprintf(&b, "  missing          %s\n", f.Path)
		}
		for _, f := range g.Ignored {
			fmt.Fprintf(&b, "  ignored          %s (%s)\n", f.Path, f.Type)
		}
		if len(g.Mismatch)+len(g.Missing)+len(g.Ignored) == 0 {
			b.WriteString("  no differences\n")
		}
	}
	if len(r.NotRecorded) > 0 {
		fmt.Fprintf(&b, "\nNot recorded: %s\n", strings.Join(r.NotRecorded, ", "))
	}
	return b.String()
}
