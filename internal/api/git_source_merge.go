package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/store"
)

// queryKeepUnset makes a git source PUT keep the stored value of every field the body leaves out.
// Opt in, because a plain PUT replaces the source and callers rely on omission to clear.
const queryKeepUnset = "keep_unset"

func decodeSetGitSource(body io.Reader) (setGitSourceRequest, map[string]json.RawMessage, error) {
	// ref: 4b87aa8739f7
	var req setGitSourceRequest
	var sent map[string]json.RawMessage
	raw, err := io.ReadAll(body)
	if err != nil {
		return req, nil, err
	}
	if err := json.Unmarshal(raw, &sent); err != nil {
		return req, nil, err
	}
	err = json.Unmarshal(raw, &req)
	return req, sent, err
}

func (rt *Router) keepUnsetGitSource(ctx context.Context, name string, req *setGitSourceRequest, sent map[string]json.RawMessage) error {
	prev, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load git source: %w", err)
	}
	mergeGitSource(req, sent, *prev)
	return nil
}

func mergeGitSource(req *setGitSourceRequest, sent map[string]json.RawMessage, prev store.GitSource) {
	has := func(k string) bool { _, ok := sent[k]; return ok }
	keep := func(k string, dst *string, v string) {
		if !has(k) {
			*dst = v
		}
	}
	keep("repo_url", &req.RepoURL, prev.RepoURL)
	keep("branch", &req.Branch, prev.Branch)
	keep("build_type", &req.BuildType, prev.BuildType)
	keep("base_directory", &req.BaseDirectory, prev.BaseDirectory)
	keep("trigger_mode", &req.TriggerMode, prev.TriggerMode)
	// A Dockerfile path or static build belongs to its build type and does not survive a change of it.
	if req.BuildType == prev.BuildType {
		keep("build_path", &req.BuildPath, prev.BuildPath)
		keep("build_command", &req.BuildCommand, prev.BuildCommand)
		keep("publish_dir", &req.PublishDir, prev.PublishDir)
	}
	// The two fan-out shapes exclude each other, so sending either replaces both.
	if !has("services") && !has("additional_services") {
		req.Services, req.AdditionalServices = prev.Services, prev.AdditionalServices
	}
	if !has("databases") {
		req.Databases = prev.Databases
	}
}
