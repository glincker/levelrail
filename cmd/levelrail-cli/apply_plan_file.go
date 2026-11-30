package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/iac"
)

// savedPlanFormat is bumped when the file layout changes; an unknown value is refused.
const savedPlanFormat = 1

// savedPlanMaxBytes bounds what `apply --plan` reads from disk.
const savedPlanMaxBytes = 64 << 20

// savedRequest is what a saved plan fixes: the documents and the options that
// shape the plan. Vars and secret values are never stored, only supplied again
// at apply time, so the file holds placeholders and nothing sensitive.
type savedRequest struct {
	Files           []apiclient.IaCFile `json:"files"`
	Attachments     map[string]string   `json:"attachments,omitempty"`
	Source          string              `json:"source,omitempty"`
	Project         string              `json:"project,omitempty"`
	Prune           bool                `json:"prune,omitempty"`
	NoDeploy        bool                `json:"no_deploy,omitempty"`
	ContinueOnError bool                `json:"continue_on_error,omitempty"`
}

// savedPlan binds a reviewed plan to the exact documents (RequestDigest) and to
// the server state it was computed against (PlanHash, keyed per install).
type savedPlan struct {
	Format        int          `json:"format"`
	CreatedAt     string       `json:"created_at"`
	RequestDigest string       `json:"request_digest"`
	PlanHash      string       `json:"plan_hash"`
	Request       savedRequest `json:"request"`
	Plan          iac.Plan     `json:"plan"`
}

func digestSavedRequest(r savedRequest) string {
	raw, _ := json.Marshal(r)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func newSavedPlan(req apiclient.IaCRequest, plan iac.Plan, now time.Time) savedPlan {
	r := savedRequest{Files: req.Files, Attachments: req.Attachments, Source: req.Source, Project: req.Project,
		Prune: req.Prune, NoDeploy: req.NoDeploy, ContinueOnError: req.ContinueOnError}
	return savedPlan{Format: savedPlanFormat, CreatedAt: now.UTC().Format(time.RFC3339), RequestDigest: digestSavedRequest(r),
		PlanHash: plan.Hash, Request: r, Plan: plan}
}

// writeSavedPlan writes through a temp file in the same directory and renames,
// so a reader never sees a half written plan and the mode is 0600 from the start.
func writeSavedPlan(path string, sp savedPlan) error {
	raw, err := json.MarshalIndent(sp, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".plan-*.tmp")
	if err != nil {
		return fmt.Errorf("write plan file: %w", err)
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write plan file: %w", err)
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write plan file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("write plan file: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return fmt.Errorf("write plan file: %w", err)
	}
	return nil
}

// readSavedPlan loads a plan file and refuses one that was edited after it was written.
func readSavedPlan(path string) (savedPlan, error) {
	f, err := os.Open(path) //nolint:gosec // the operator names the plan file
	if err != nil {
		return savedPlan{}, fmt.Errorf("read plan file: %w", err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, savedPlanMaxBytes+1))
	if err != nil {
		return savedPlan{}, fmt.Errorf("read plan file: %w", err)
	}
	if len(raw) > savedPlanMaxBytes {
		return savedPlan{}, newValidationError("plan file %s is larger than %d MiB", path, savedPlanMaxBytes>>20)
	}
	var sp savedPlan
	if err := json.Unmarshal(raw, &sp); err != nil {
		return savedPlan{}, newValidationError("plan file %s is not a saved plan: %v", path, err)
	}
	if sp.Format != savedPlanFormat {
		return savedPlan{}, newValidationError("plan file %s has format %d, this CLI reads format %d", path, sp.Format, savedPlanFormat)
	}
	if sp.PlanHash == "" || sp.RequestDigest != digestSavedRequest(sp.Request) {
		return savedPlan{}, newValidationError("plan file %s was modified after it was written; plan again with --dry-run --out", path)
	}
	return sp, nil
}

// requestFromSavedPlan rebuilds the request from the file. Placeholder values and
// secrets come from this run's flags, since the file never holds them.
func requestFromSavedPlan(sp savedPlan, af *applyFlags, lookupEnv func(string) (string, bool)) (apiclient.IaCRequest, error) {
	vars, err := resolveVars(sp.Request.Files, varSources{vars: af.vars, varFiles: af.varFiles, values: af.values, allowEnv: af.allowEnv}, lookupEnv)
	if err != nil {
		return apiclient.IaCRequest{}, err
	}
	secrets, err := resolveSecretFlags(af.secrets, lookupEnv)
	if err != nil {
		return apiclient.IaCRequest{}, err
	}
	r := sp.Request
	return apiclient.IaCRequest{
		Files: r.Files, Attachments: r.Attachments, Source: r.Source, Project: r.Project, Prune: r.Prune,
		NoDeploy: r.NoDeploy, ContinueOnError: r.ContinueOnError, Vars: vars, Secrets: secrets,
	}, nil
}

// planDrift names what differs between the reviewed plan and the plan computed now.
func planDrift(saved, now iac.Plan) []string {
	index := func(p iac.Plan) map[string]string {
		m := map[string]string{}
		for _, c := range p.Changes {
			if c.Action == iac.ActionNoop {
				continue
			}
			fields, _ := json.Marshal(c.Fields)
			m[c.Key()] = string(c.Action) + " " + string(fields)
		}
		return m
	}
	a, b := index(saved), index(now)
	var out []string
	for k, v := range a {
		switch other, ok := b[k]; {
		case !ok:
			out = append(out, k+": reviewed but no longer planned")
		case other != v:
			out = append(out, k+": changed since it was reviewed")
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k+": planned now but not in the reviewed plan")
		}
	}
	sort.Strings(out)
	return out
}

// checkSavedPlan refuses to apply when the live plan no longer matches the saved one.
func checkSavedPlan(sp savedPlan, now iac.Plan) error {
	if now.Hash == sp.PlanHash {
		return nil
	}
	msg := "the saved plan is stale: the files or the live state changed since it was made, so nothing was applied; plan again with --dry-run --out"
	if d := planDrift(sp.Plan, now); len(d) > 0 {
		msg += ":\n  " + strings.Join(d, "\n  ")
	} else {
		msg += " (the plan hash differs; supplied values or secret names may differ)"
	}
	return errors.New(msg)
}
