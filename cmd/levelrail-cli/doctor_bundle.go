package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/diagbundle"
)

// runDoctorBundle gathers versions, doctor checks, runtime settings and node state, then saves them redacted to path.
func runDoctorBundle(ctx context.Context, path, prog, tokenFlag, apiURLFlag, profileFlag string, local bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), jsonOut bool) int {
	now := time.Now().UTC()
	if path == "" {
		path = "levelrail-doctor-bundle-" + now.Format("20060102-150405") + ".zip"
	}
	meta := map[string]any{"generated_at": now.Format(time.RFC3339), "cli": localVersionInfo(), "os": runtime.GOOS, "arch": runtime.GOARCH, "go": runtime.Version()}
	files := []diagbundle.File{}
	var failures []string
	token := ""
	if local || !doctorServerConfigured(tokenFlag, apiURLFlag, profileFlag, prog, lookupEnv) {
		meta["mode"] = "local only, no control plane configured"
		files = append(files, diagbundle.File{Name: "doctor.json", Data: localDoctorReport(ctx, lookupEnv)})
	} else {
		meta["mode"] = "control plane"
		token = resolveToken(tokenFlag, lookupEnv, prog, resolveProfile(profileFlag, lookupEnv))
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		// Only a server without the route (404/405) or an unreachable one falls back; 403, 413 and 429 are real answers.
		zipBytes, err := client.DownloadDiagnosticsBundle(ctx)
		if err == nil {
			return saveServerBundle(path, zipBytes, stdout, stderr, jsonOut)
		}
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode != http.StatusNotFound && apiErr.StatusCode != http.StatusMethodNotAllowed {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if id, err := client.GetInstanceIdentity(ctx); err != nil {
			failures = append(failures, "instance id: "+err.Error())
		} else {
			meta["instance_id"], meta["fingerprint"] = id.InstanceID, id.Fingerprint
		}
		if up, err := client.GetUpdates(ctx); err != nil {
			failures = append(failures, "server version: "+err.Error())
		} else {
			meta["server"] = up
		}
		if rep, err := client.GetSystemDoctor(ctx); err != nil {
			failures = append(failures, "doctor: "+err.Error())
		} else {
			files = append(files, diagbundle.File{Name: "doctor.json", Data: rep})
		}
		if st, err := client.GetRuntimeSettings(ctx); err != nil {
			failures = append(failures, "settings: "+err.Error())
		} else {
			if scrubbed, err := diagbundle.ScrubSettings(st); err != nil {
				failures = append(failures, "settings: "+err.Error())
			} else {
				files = append(files, diagbundle.File{Name: "settings.json", Data: scrubbed})
			}
		}
		if nodes, err := client.ListNodes(ctx); err != nil {
			failures = append(failures, "nodes: "+err.Error())
		} else {
			if scrubbed, err := diagbundle.ScrubNodes(nodes); err != nil {
				failures = append(failures, "nodes: "+err.Error())
			} else {
				files = append(files, diagbundle.File{Name: "nodes.json", Data: scrubbed})
			}
		}
	}
	files = append([]diagbundle.File{{Name: "versions.json", Data: meta}}, files...)

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the path is the one the operator asked for
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create bundle: %w", err))
	}
	if err := diagbundle.Write(f, diagbundle.Options{Files: files, Failures: failures, Token: token, Now: now}); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write bundle: %w", err))
	}
	if err := f.Close(); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write bundle: %w", err))
	}
	_, _ = fmt.Fprintf(stdout, "support bundle written to %s (secrets redacted; skim it before attaching it to an issue)\n", path)
	if len(failures) > 0 {
		_, _ = fmt.Fprintf(stderr, "%d section(s) could not be collected, see errors.txt in the bundle\n", len(failures))
	}
	return exitOK
}

// saveServerBundle writes a zip the control plane already redacted.
func saveServerBundle(path string, data []byte, stdout, stderr io.Writer, jsonOut bool) int {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the path is the one the operator asked for
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create bundle: %w", err))
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write bundle: %w", err))
	}
	if err := f.Close(); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("write bundle: %w", err))
	}
	_, _ = fmt.Fprintf(stdout, "support bundle written to %s (built by the control plane, secrets redacted; skim it before attaching it to an issue)\n", path)
	return exitOK
}
