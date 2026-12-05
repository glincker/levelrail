package platformimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
)

// Environment variables that bound a recording.
const (
	RecordMaxBytesEnv = "APP_IMPORT_RECORD_MAX_BYTES"
	RecordSamplesEnv  = "APP_IMPORT_RECORD_SAMPLES"
)

const (
	defaultRecordMaxBytes = 4 << 20
	defaultRecordSamples  = 3
	// recordShapeCap bounds the extra samples kept only because they show a new shape.
	recordShapeCap = 50
	recordManifest = "manifest.json"
)

// Fixture is the redacted record of every reply from one source route.
type Fixture struct {
	Platform Platform `json:"platform"`
	Route    string   `json:"route"`
	Replies  int      `json:"replies"`
	Statuses []int    `json:"statuses"`
	Samples  []any    `json:"samples"`
}

// RecordManifest lists what a recording wrote.
type RecordManifest struct {
	Platform     Platform `json:"platform"`
	Files        []string `json:"files"`
	WithheldKeys int      `json:"withheld_keys"`
	Skipped      int      `json:"skipped_replies"`
	Incomplete   bool     `json:"incomplete"`
}

// RecordOptions configure Record.
type RecordOptions struct {
	Client ClientOptions
	// KeepFields are extra field names the operator approved to appear as written.
	KeepFields []string
}

type recordState struct {
	f    *Fixture
	seen map[string]bool
}

// checkRecordDir refuses a directory that already holds anything, so nothing is overwritten.
func checkRecordDir(dir string) error {
	// ref: 058cc78f8e72
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read output directory: %w", err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("output directory %s is not empty, nothing is overwritten", dir)
	}
	return nil
}

func sourceRequester(s Source) *requester {
	switch x := s.(type) {
	case *CoolifySource:
		return x.r
	case *DokploySource:
		return x.r
	case *CapRoverSource:
		return x.r
	case *HerokuSource:
		return x.r
	case *VercelSource:
		return x.r
	case *RenderSource:
		return x.r
	default:
		return nil
	}
}

// Record reads a source the way an import does and writes redacted response fixtures into dir.
// A discovery error is returned together with the manifest of what was captured before it.
func Record(ctx context.Context, platform Platform, baseURL, token, dir string, o RecordOptions) (*RecordManifest, error) {
	routes := recordRoutes(platform)
	if routes == nil {
		return nil, fmt.Errorf("recording is not supported for platform %q", platform)
	}
	if err := checkRecordDir(dir); err != nil {
		return nil, err
	}
	src, err := NewSource(platform, baseURL, token, o.Client)
	if err != nil {
		return nil, err
	}
	req := sourceRequester(src)
	if req == nil {
		return nil, fmt.Errorf("recording is not supported for platform %q", platform)
	}
	maxBytes, keep := envInt(os.Getenv, RecordMaxBytesEnv, defaultRecordMaxBytes), envInt(os.Getenv, RecordSamplesEnv, defaultRecordSamples)
	red := newRedactor(routes, o.KeepFields)
	states := map[string]*recordState{}
	man := &RecordManifest{Platform: platform}
	total := 0
	req.observe = func(method, path string, status int, body []byte) {
		// The only non-GET is the login exchange, which is never recorded.
		if method != http.MethodGet {
			return
		}
		rt, ok := matchRoute(routes, path)
		if !ok {
			man.Skipped++
			return
		}
		st := states[rt.pattern]
		if st == nil {
			st = &recordState{f: &Fixture{Platform: platform, Route: rt.pattern, Samples: []any{}}, seen: map[string]bool{}}
			states[rt.pattern] = st
		}
		st.f.Replies++
		if !containsInt(st.f.Statuses, status) {
			st.f.Statuses = append(st.f.Statuses, status)
		}
		// Error bodies are free text, so only the status is kept.
		if status < 200 || status > 299 {
			return
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			man.Skipped++
			return
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			man.Skipped++
			return
		}
		clean := trimArrays(red.value(v, rt.typ, "", false, 0), keep, recordShapeCap)
		added := addsShape(clean, "", st.seen)
		if (len(st.f.Samples) >= keep && !added) || len(st.f.Samples) >= recordShapeCap {
			return
		}
		enc, err := json.Marshal(clean)
		if err != nil || total+len(enc) > maxBytes {
			man.Skipped++
			man.Incomplete = true
			return
		}
		total += len(enc)
		st.f.Samples = append(st.f.Samples, clean)
	}
	_, derr := src.Discover(ctx)
	if len(states) == 0 {
		if derr != nil {
			return nil, derr
		}
		return nil, errors.New("the source returned nothing that could be recorded")
	}
	man.WithheldKeys = red.withheld
	man.Incomplete = man.Incomplete || derr != nil
	if err := writeRecording(dir, states, man, token); err != nil {
		return nil, err
	}
	return man, derr
}

func containsInt(list []int, n int) bool {
	for _, v := range list {
		if v == n {
			return true
		}
	}
	return false
}

func writeRecording(dir string, states map[string]*recordState, man *RecordManifest, token string) error {
	patterns := make([]string, 0, len(states))
	for p := range states {
		patterns = append(patterns, p)
	}
	sort.Strings(patterns)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	for i, p := range patterns {
		name := fmt.Sprintf("%s-%02d.json", man.Platform, i+1)
		if err := writeFixtureFile(filepath.Join(dir, name), states[p].f, token); err != nil {
			return err
		}
		man.Files = append(man.Files, name)
	}
	return writeFixtureFile(filepath.Join(dir, recordManifest), man, token)
}

func writeFixtureFile(path string, v any, token string) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode fixture: %w", err)
	}
	// Last line of defense: redaction should make this impossible.
	if len(token) >= 8 && bytes.Contains(data, []byte(token)) {
		return errors.New("refusing to write a fixture that contains the source token")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // operator-chosen output directory
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	_, werr := f.Write(append(data, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return fmt.Errorf("write %s: %w", path, werr)
	}
	return nil
}
