// Wire type for a project, GET /api/v1/projects, GET/DELETE
// /api/v1/projects/{id}, POST /api/v1/projects (internal/api/
// projects.go's projectResource). Same snake_case-matches-wire-shape
// convention appDetail.ts/nodeDetail.ts document: an internal admin
// dashboard talking to one frozen backend contract, not a public SDK.
//
// A project is a lightweight, non-auth organizational label
// (internal/api/projects.go's own package doc comment): no owner, no
// member list, no permission of any kind. It groups AppDetail/
// DatabaseResource rows via their own project_id field, nothing more.

export interface ProjectResource {
  id: string
  name: string
  created_at: string
  // org_id carries `omitempty` on the Go side: empty means not filed
  // under any organization. Response-only, set via
  // PUT /api/v1/projects/{id}/organization (useSetProjectOrganization).
  org_id?: string
  // The environment new apps land in when none is picked.
  default_environment_id?: string
  // Literal facts for the wall card (internal/api/project_summary.go).
  summary?: ProjectSummary
}

export interface ProjectSummary {
  environments?: string[]
  last_deploy_at?: string
  stack?: string[]
}

// Wire type for POST /api/v1/projects/{id}/stop and .../start
// (internal/api's projectLifecycleResult): which apps and databases in
// the project succeeded or failed the requested state change.
export interface ProjectLifecycleResult {
  succeeded_apps: string[]
  succeeded_databases: string[]
  failed_apps?: string[]
  failed_databases?: string[]
  /** Started apps whose saved changes went live without approval. */
  released_apps?: string[]
  skipped_apps?: { name: string; reason: string }[]
  skipped_databases?: { name: string; reason: string }[]
}

// Wire type for POST /api/v1/projects/{id}/restart's response
// (internal/api/project_restart.go's projectRestartResponse): which
// apps a bulk restart succeeded, failed or was skipped on.
export interface ProjectRestartResponse {
  restarted_count: number
  apps: string[]
  failed?: string[]
  skipped?: { name: string; reason: string }[]
}
