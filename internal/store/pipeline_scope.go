package store

import "strings"

// Pipeline scopes: who owns a pipeline.
const (
	PipelineScopeApp      = "app"
	PipelineScopeProject  = "project"
	PipelineScopeInstance = "instance"
)

// Owner keys stored in app_name for pipelines without an app. "@" is not
// valid in an app name, and app routes refuse it.
const (
	pipelineOwnerPrefix = "@"
	instanceOwner       = "@instance"
	projectOwnerPrefix  = "@project:"
)

// InstancePipelineOwner is the owner key of instance scoped pipelines.
func InstancePipelineOwner() string { return instanceOwner }

// ProjectPipelineOwner is the owner key of a project's pipelines.
func ProjectPipelineOwner(projectID string) string { return projectOwnerPrefix + projectID }

// IsReservedPipelineOwner reports whether name is an owner key, not an app.
func IsReservedPipelineOwner(name string) bool { return strings.HasPrefix(name, pipelineOwnerPrefix) }

// ParsePipelineOwner returns the scope of an owner key and, for a project
// scope, the project ID.
func ParsePipelineOwner(owner string) (scope, projectID string) {
	// ref: 4af7bf3e3881
	if id, ok := strings.CutPrefix(owner, projectOwnerPrefix); ok {
		return PipelineScopeProject, id
	}
	if IsReservedPipelineOwner(owner) {
		return PipelineScopeInstance, ""
	}
	return PipelineScopeApp, ""
}

// PipelineOwnerApp is the app behind an owner key, "" when there is none.
func PipelineOwnerApp(owner string) string {
	if IsReservedPipelineOwner(owner) {
		return ""
	}
	return owner
}
