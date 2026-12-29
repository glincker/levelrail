package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/diagbundle"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionDiagnosticsBundle names the audit row written for each download.
const AuditActionDiagnosticsBundle = "system.diagnostics_bundle"

// One build at a time: collecting every section runs the doctor checks, which is not cheap.
var diagBundleBusy atomic.Bool

// handleDiagnosticsBundle handles GET /api/v1/system/diagnostics-bundle: the same redacted zip as
// "doctor --bundle" (versions, doctor checks,
// runtime settings, nodes, environment names, runtime facts, recent logs).
func (rt *Router) handleDiagnosticsBundle(w http.ResponseWriter, r *http.Request) {
	// ref: e276a2c64948
	if !diagBundleBusy.CompareAndSwap(false, true) {
		w.Header().Set("Retry-After", "10")
		writeError(w, http.StatusTooManyRequests, "a diagnostics bundle is already being built, try again shortly")
		return
	}
	defer diagBundleBusy.Store(false)

	now := time.Now().UTC()
	meta := map[string]any{"generated_at": now.Format(time.RFC3339), "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version(), "mode": "control plane"}
	opts := diagbundle.Options{Now: now, MaxBytes: int64(rt.settingInt(r.Context(), runtimesettings.KeySystemDiagnosticsBundleMaxMB, diagbundle.DefaultMaxMB)) << 20}
	opts.Token, _ = bearerToken(r)
	var captured int64
	tooLarge := false
	section := func(name, what string, h http.HandlerFunc) any {
		v, n, err := rt.captureJSON(r, h)
		if err != nil {
			opts.Failures = append(opts.Failures, what+": "+err.Error())
			return nil
		}
		// Stop early: a section past the cap would only be buffered to be thrown away.
		if captured += n; opts.MaxBytes > 0 && captured > opts.MaxBytes {
			tooLarge = true
		}
		scrub := map[string]func(any) (any, error){"nodes.json": diagbundle.ScrubNodes, "settings.json": diagbundle.ScrubSettings}[name]
		if scrub != nil {
			if v, err = scrub(v); err != nil {
				opts.Failures = append(opts.Failures, what+": "+err.Error())
				return nil
			}
		}
		opts.Files = append(opts.Files, diagbundle.File{Name: name, Data: v})
		return v
	}
	if v, err := rt.captureJSONValue(r, rt.handleInstanceIdentity); err != nil {
		opts.Failures = append(opts.Failures, "instance id: "+err.Error())
	} else {
		meta["instance"] = v
	}
	if v, err := rt.captureJSONValue(r, rt.handleGetUpdates); err != nil {
		opts.Failures = append(opts.Failures, "server version: "+err.Error())
	} else {
		meta["server"] = v
	}
	for _, sec := range []struct {
		name, what string
		h          http.HandlerFunc
	}{{"doctor.json", "doctor", rt.handleSystemDoctor}, {"settings.json", "settings", rt.handleListRuntimeSettings}, {"nodes.json", "nodes", rt.handleListNodes}} {
		if tooLarge {
			break
		}
		section(sec.name, sec.what, sec.h)
	}
	if tooLarge {
		writeError(w, http.StatusRequestEntityTooLarge, "the diagnostics bundle is over the size limit; raise "+runtimesettings.KeySystemDiagnosticsBundleMaxMB)
		return
	}
	opts.Files = append([]diagbundle.File{
		{Name: "versions.json", Data: meta},
		{Name: "env.json", Data: diagbundle.RedactEnv(os.Environ(), safeEnvNames(), "APP_", "LEVELRAIL_")},
		{Name: "runtime.json", Data: rt.diagnosticsRuntimeFacts(r.Context())},
	}, opts.Files...)
	if logs := diagbundle.Recent.Text(); logs != "" {
		opts.Files = append(opts.Files, diagbundle.File{Name: "logs.jsonl", Text: logs})
	}
	// The execution trace cannot be redacted, so only an instance admin gets it.
	if snap := rt.slowRequests.flight.snapshot(); snap != nil && rt.callerIsInstanceAdmin(r) {
		if opts.MaxBytes > 0 && captured+int64(len(snap)) > opts.MaxBytes {
			opts.Failures = append(opts.Failures, "flight trace: over the bundle size limit")
		} else {
			opts.Files = append(opts.Files, diagbundle.File{Name: "flight-trace.out", Raw: snap})
		}
	}

	var buf bytes.Buffer
	if err := diagbundle.Write(&buf, opts); err != nil {
		if errors.Is(err, diagbundle.ErrTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "the diagnostics bundle is over the size limit; raise "+runtimesettings.KeySystemDiagnosticsBundleMaxMB)
			return
		}
		rt.internalError(w, "api: diagnostics bundle", err)
		return
	}
	rt.auditDiagnosticsBundle(r, buf.Len())
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="levelrail-diagnostics-%s.zip"`, now.Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// callerIsInstanceAdmin resolves the caller's abilities; an error reads as not an admin.
func (rt *Router) callerIsInstanceAdmin(r *http.Request) bool {
	abilities, err := rt.callerAbilities(r)
	return err == nil && rt.isInstanceAdmin(r, abilities)
}

// safeEnvNames are the env names whose values cannot carry a credential.
func safeEnvNames() map[string]bool {
	safe := map[string]bool{"APP_LOG_LEVEL": true}
	for _, d := range runtimesettings.Definitions() {
		if !d.Sensitive && d.Env != "" && (d.Kind == runtimesettings.KindBool || d.Kind == runtimesettings.KindInt || d.Kind == runtimesettings.KindDuration) {
			safe[d.Env] = true
		}
	}
	return safe
}

// diagnosticsRuntimeFacts reports process and Docker state; a Docker error is reported, not fatal.
func (rt *Router) diagnosticsRuntimeFacts(ctx context.Context) map[string]any {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	dk := map[string]any{"configured": rt.dockerPinger != nil}
	if rt.dockerPinger != nil {
		err := rt.dockerPinger.Ping(ctx)
		dk["connected"] = err == nil
		if err != nil {
			dk["error"] = err.Error()
		}
	}
	if version := rt.dockerEngineVersion(); version != nil {
		if v, err := version(ctx); err == nil {
			dk["server_version"] = v
		}
	}
	if rt.dockerDiskUsage != nil {
		if du, err := rt.dockerDiskUsage.DiskUsage(ctx); err == nil {
			dk["disk_usage"] = du
		}
	}
	return map[string]any{"cpus": runtime.NumCPU(), "goroutines": runtime.NumGoroutine(), "heap_bytes": mem.HeapAlloc, "sys_bytes": mem.Sys, "docker": dk}
}

// captureJSON runs a read handler in process and decodes its JSON body, so the bundle carries exactly what the API shows.
func (rt *Router) captureJSON(r *http.Request, h http.HandlerFunc) (any, int64, error) {
	rec := httptest.NewRecorder()
	h(rec, r.Clone(r.Context()))
	if rec.Code < 200 || rec.Code >= 300 {
		return nil, 0, fmt.Errorf("status %d", rec.Code)
	}
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		return nil, 0, err
	}
	return v, int64(rec.Body.Len()), nil
}

func (rt *Router) captureJSONValue(r *http.Request, h http.HandlerFunc) (any, error) {
	v, _, err := rt.captureJSON(r, h)
	return v, err
}

func (rt *Router) auditDiagnosticsBundle(r *http.Request, size int) {
	if rt.auditLog == nil {
		return
	}
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: diagnostics bundle audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: http.MethodGet, Path: "/api/v1/system/diagnostics-bundle", StatusCode: http.StatusOK,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionDiagnosticsBundle, Detail: fmt.Sprintf(`{"bytes":%d}`, size),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: diagnostics bundle audit save failed", slog.String("error", err.Error()))
	}
}
