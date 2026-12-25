package api

import (
	"context"
	"log/slog"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/erroringest"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcemap"
	"github.com/glincker/levelrail/internal/telemetry"
)

// sourceMapReadFactor times the upload limit caps the map bytes one issue read decodes,
// since frame file names come from whoever holds the DSN.
const sourceMapReadFactor = 4

type errorFramePosition struct {
	Filename string `json:"filename,omitempty"`
	Function string `json:"function,omitempty"`
	Lineno   int    `json:"lineno,omitempty"`
	Colno    int    `json:"colno,omitempty"`
}

type errorFrameResource struct {
	Filename string `json:"filename,omitempty"`
	AbsPath  string `json:"abs_path,omitempty"`
	Module   string `json:"module,omitempty"`
	Function string `json:"function,omitempty"`
	Lineno   int    `json:"lineno,omitempty"`
	Colno    int    `json:"colno,omitempty"`
	InApp    *bool  `json:"in_app,omitempty"`
	// SourceMapped marks a frame rewritten to its original position; Generated is what arrived.
	SourceMapped bool                `json:"source_mapped,omitempty"`
	Generated    *errorFramePosition `json:"generated,omitempty"`
}

type errorExceptionResource struct {
	Type   string               `json:"type,omitempty"`
	Value  string               `json:"value,omitempty"`
	Frames []errorFrameResource `json:"frames"`
}

type frameRef struct{ event, exception, frame int }

type sourceMapKey struct{ release, file string }

// resolveErrorStacks fills each event's stack traces, mapped to original sources where a map matches.
func (rt *Router) resolveErrorStacks(ctx context.Context, resourceID string, samples []telemetry.ErrorSample, events []errorEventResource) {
	// ref: b27938873bb1
	wanted := map[sourceMapKey][]frameRef{}
	var order []sourceMapKey
	for i, sample := range samples {
		platform, exceptions := erroringest.Exceptions([]byte(sample.Raw))
		for j, ex := range exceptions {
			res := errorExceptionResource{Type: ex.Type, Value: ex.Value, Frames: make([]errorFrameResource, len(ex.Frames))}
			for k, f := range ex.Frames {
				res.Frames[k] = errorFrameResource{
					Filename: f.Filename, AbsPath: f.AbsPath, Module: f.Module, Function: f.Function,
					Lineno: f.Lineno, Colno: f.Colno, InApp: f.InApp,
				}
				file := frameFile(f)
				if file == "" || f.Lineno == 0 || f.Colno == 0 {
					continue
				}
				key := sourceMapKey{release: sample.Release, file: file}
				if wanted[key] == nil {
					order = append(order, key)
				}
				wanted[key] = append(wanted[key], frameRef{event: i, exception: j, frame: k})
			}
			events[i].Exceptions = append(events[i].Exceptions, res) //nolint:gosec // callers pass one event per sample
		}
		events[i].platform = platform //nolint:gosec // callers pass one event per sample
	}
	rt.applySourceMaps(ctx, resourceID, order, wanted, events)
}

func (rt *Router) applySourceMaps(ctx context.Context, resourceID string, order []sourceMapKey, wanted map[sourceMapKey][]frameRef, events []errorEventResource) {
	st, ok := rt.errTrack.store.(sourceMapStore)
	if !ok {
		return
	}
	budget := sourceMapReadFactor * int64(rt.changesSettings().Limit(ctx, runtimesettings.KeyErrorsSourceMapMaxBytes))
	var read int64
	names := map[frameRef]string{}
	// File names and releases come from the sender, so cap the lookups one read makes.
	order = order[:min(len(order), rt.changesSettings().Limit(ctx, runtimesettings.KeyErrorsSourceMapFiles))]
	for _, key := range order {
		refs := wanted[key]
		var data []byte
		found := false
		if key.release != "" && read < budget && ctx.Err() == nil {
			var err error
			data, found, err = st.GetSourceMap(ctx, resourceID, key.release, key.file)
			if err != nil {
				rt.logger.Warn("api: read source map failed", slog.String("file", key.file), slog.String("error", err.Error()))
				continue
			}
		} else if key.release != "" {
			continue
		}
		if !found {
			noteMissingSourceMap(key.file, refs, events)
			continue
		}
		read += int64(len(data))
		m, err := sourcemap.Parse(data)
		if err != nil {
			rt.logger.Warn("api: stored source map is unreadable", slog.String("file", key.file), slog.String("error", err.Error()))
			continue
		}
		positions := make([]sourcemap.Position, len(refs))
		for i, ref := range refs {
			f := events[ref.event].Exceptions[ref.exception].Frames[ref.frame]
			positions[i] = sourcemap.Position{Line: f.Lineno - 1, Column: f.Colno - 1}
		}
		for i, orig := range m.Lookup(positions) {
			if orig == nil {
				continue
			}
			ref := refs[i]
			f := &events[ref.event].Exceptions[ref.exception].Frames[ref.frame]
			f.Generated = &errorFramePosition{Filename: f.Filename, Function: f.Function, Lineno: f.Lineno, Colno: f.Colno}
			f.Filename, f.Lineno, f.Colno, f.SourceMapped = orig.Source, orig.Line+1, orig.Column+1, true
			names[ref] = orig.Name
		}
	}
	// The name at a call site is the callee's, so a frame takes it from its caller (the frame before).
	for ref, name := range names {
		frames := events[ref.event].Exceptions[ref.exception].Frames
		if next := ref.frame + 1; name != "" && next < len(frames) && frames[next].SourceMapped {
			frames[next].Function = name
		}
	}
}

// frameFile is the minified file name a map is matched by.
func frameFile(f erroringest.Frame) string {
	if f.Filename != "" {
		return sourcemap.Basename(f.Filename)
	}
	return sourcemap.Basename(f.AbsPath)
}

// noteMissingSourceMap records a file only when its frames look like minified browser code.
func noteMissingSourceMap(file string, refs []frameRef, events []errorEventResource) {
	if !isScriptFile(file) {
		return
	}
	for _, ref := range refs {
		e := &events[ref.event]
		f := e.Exceptions[ref.exception].Frames[ref.frame]
		if looksMinified(e.platform, file, f) && !slices.Contains(e.MissingSourceMaps, file) {
			e.MissingSourceMaps = append(e.MissingSourceMaps, file)
		}
	}
}

func isScriptFile(file string) bool {
	for _, ext := range []string{".js", ".mjs", ".cjs"} {
		if strings.HasSuffix(file, ext) {
			return true
		}
	}
	return false
}

func looksMinified(platform, file string, f errorFrameResource) bool {
	url := f.AbsPath
	if url == "" {
		url = f.Filename
	}
	browser := platform == "javascript" && (strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://"))
	// Line 1, one or two letter names and ".min." are what bundlers leave behind.
	return browser && (f.Lineno == 1 || len(f.Function) == 1 || len(f.Function) == 2 || strings.Contains(file, ".min."))
}
