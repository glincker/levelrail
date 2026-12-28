import type { AppStatusSummary } from './appDetail'

// Wire type for GET /api/v1/apps/{name}/previews
// (internal/api/preview_environments_handlers.go's
// handleListPreviewEnvironments, previewEnvironmentResource): one active
// preview environment per open pull request against a git-connected,
// preview-enabled app.
export type PreviewEnvironmentStatus =
  | 'deploying'
  | 'active'
  | 'failed'
  | 'awaiting_approval'
  | 'limit_reached'
  | 'removing'

export interface PreviewEnvironment {
  app_name: string
  pr_number: number
  preview_app_id: string
  branch: string
  head_sha: string
  domain?: string
  status: PreviewEnvironmentStatus
  status_reason?: string
  // One word for what to show, see lib/previewState. Absent on older servers or when unknown.
  state?: string
  // Dashboard path of the captured mail, absent without an inbox or without read access.
  mail_url?: string
  created_at: string
  updated_at: string
  stale: boolean
  expires_at?: string
  extended?: boolean
  stopped?: boolean
  is_fork: boolean
  head_repo?: string
  // Absent on older servers; the card then falls back to the app policy.
  gated?: boolean
  ephemeral_databases?: PreviewEphemeralDatabase[]
  database_isolations?: PreviewDatabaseIsolation[]
  // true when the databases could not be read: an empty list is not "none".
  databases_unknown?: boolean
}

// PreviewEphemeralDatabase mirrors internal/api's
// previewEphemeralDatabaseResource: one disposable, preview-scoped
// database instance provisioned for a databases: entry with
// ephemeralInPreviews set (internal/spec.Database.EphemeralInPreviews).
// `status` only ever tracks this row's own bookkeeping
// (provisioned/teardown_failed); `ready` is the underlying container's
// live reconcile status, the same shape GET /api/v1/databases already
// returns per database.
export interface PreviewEphemeralDatabase {
  source_key: string
  database_name: string
  engine: string
  version: string
  status: 'provisioned' | 'teardown_failed'
  status_reason?: string
  ready: AppStatusSummary
  created_at: string
  updated_at: string
}

// PreviewDatabaseIsolation mirrors internal/api's
// previewDatabaseIsolationResource: one isolated credential (a Postgres
// role, or a Redis ACL user) provisioned on an existing (not
// preview-owned) database for a databases: entry with isolatedInPreviews
// set (internal/spec.Database.IsolatedInPreviews). The credential's
// password is never included here.
export interface PreviewDatabaseIsolation {
  source_key: string
  database_name: string
  role_name: string
  isolated: boolean
  status: 'provisioned' | 'teardown_failed'
  status_reason?: string
  created_at: string
  updated_at: string
}

export type PreviewOnLimit = 'evict_oldest' | 'reject' | 'queue'

// GET/PUT /api/v1/apps/{name}/preview-policy (internal/api's
// previewPolicyResource): the app's preview policy plus live usage against
// the platform caps. A cap of 0 means unlimited.
export interface PreviewPolicy {
  on_limit: PreviewOnLimit
  allow_fork_previews: boolean
  ttl_hours: number
  effective_ttl_hours: number
  max_per_app: number
  live_count: number
  max_total: number
  live_total: number
  max_previews: number
  memory_limit: string
  cpu_limit: number
  effective_memory: string
  effective_cpu: number
  idle_sleep_minutes: number
  effective_idle_sleep_minutes: number
  database_strategy: PreviewDatabaseStrategy
  seed_database: string
  seed_mask_profile?: string
  seed_unmasked?: boolean
  allow_fork_secrets: boolean
  gate_basic_auth: boolean
  gate_username: string
  gate_password_set: boolean
  // Absent on older servers: treated as an operator set password.
  gate_generated?: boolean
  allow_indexing: boolean
  migrate_command: string
  migrate_timeout_seconds: number
  effective_migrate_timeout_seconds: number
  image_tag_template: string
  exclude_services: string[]
  require_label: string
  target_branches: string[]
  head_include: string[]
  head_exclude: string[]
  require_labels: string[]
  // Absent on older servers: off.
  catch_mail?: boolean
  // Absent on older servers, which never run preview workers.
  run_workers?: boolean
  // Only on a change response: hosts left alone, they have their own password.
  gate_kept_domains?: string[]
}

export type PreviewDatabaseStrategy = 'none' | 'shared' | 'fresh' | 'seed'

export interface PreviewPolicyUpdate {
  catch_mail?: boolean
  on_limit?: PreviewOnLimit
  allow_fork_previews?: boolean
  ttl_hours?: number
  max_previews?: number
  memory_limit?: string
  cpu_limit?: number
  idle_sleep_minutes?: number
  database_strategy?: PreviewDatabaseStrategy
  seed_database?: string
  seed_mask_profile?: string
  allow_fork_secrets?: boolean
  gate_basic_auth?: boolean
  gate_username?: string
  gate_password?: string
  allow_indexing?: boolean
  migrate_command?: string
  migrate_timeout_seconds?: number
  image_tag_template?: string
  exclude_services?: string[]
  require_label?: string
  target_branches?: string[]
  head_include?: string[]
  head_exclude?: string[]
  require_labels?: string[]
  run_workers?: boolean
}

// POST .../preview-policy/reveal-gate-password. Never cached: the caller
// holds it in component state only.
export interface PreviewGateCredentials {
  username: string
  password: string
  hideAfterSeconds: number
}

// POST .../preview-policy/rotate-gate-password.
export interface PreviewGateRotation {
  rotated: boolean
  previewsUpdated: number
  failedDomains: string[]
  keptDomains: string[]
}
