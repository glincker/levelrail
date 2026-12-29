// Wire types for storage destinations and log archive, matching
// internal/api/storage_destinations.go and internal/api/log_archive.go.
// Credentials are write-only: they appear on the create request and never
// in a response.

export type StoragePreset =
  'aws' | 'r2' | 'b2' | 'minio' | 'wasabi' | 'gcs' | 'oracle' | 'custom'

export interface StorageProvider {
  id: StoragePreset
  label: string
  endpoint_template?: string
  default_region?: string
  path_style: boolean
  needs_account_id: boolean
  needs_region: boolean
  needs_endpoint: boolean
}

export type StorageKind = 's3' | 'agent'

export type StorageDataClass =
  'backups' | 'archives' | 'artifacts' | 'cache' | 'dumps'

export interface StorageDestination {
  id: string
  name: string
  preset: StoragePreset | 'agent'
  kind: StorageKind
  node_id?: string
  directory?: string
  quota_bytes: number
  used_bytes: number
  objects: number
  over_quota: boolean
  monthly_cost_usd: number
  default_for: StorageDataClass[]
  provider: string
  endpoint?: string
  region?: string
  bucket: string
  path_style: boolean
  account_id?: string
  created_at: string
  archive_policies: number
}

export interface CreateStorageDestinationRequest {
  name: string
  preset: StoragePreset
  endpoint?: string
  region?: string
  bucket: string
  account_id?: string
  path_style?: boolean
  access_key_id?: string
  secret_access_key?: string
  /** Saved connection whose key the server uses instead of typed ones. */
  use_connection?: string
  verify: boolean
  quota_bytes?: number
}

export interface CreateNodeStorageDestinationRequest {
  kind: 'agent'
  name: string
  node_id: string
  directory?: string
  quota_bytes?: number
  verify: boolean
}

export type UpdateStorageDestinationRequest = Partial<
  Omit<CreateStorageDestinationRequest, 'verify'>
> & { name: string; preset: StoragePreset; bucket: string }

export interface StorageDefault {
  data_class: StorageDataClass
  target_id: string
  updated_at: string
}

export interface StorageDefaults {
  classes: StorageDataClass[]
  defaults: StorageDefault[]
}

export type StorageFix =
  | 'edit_credentials'
  | 'edit_bucket'
  | 'edit_region'
  | 'edit_endpoint'
  | 'enable_path_style'
  | 'sync_clock'
  | 'edit_policy'
  | 'reconnect_node'
  | 'enable_node_storage'

export interface StorageProbeStep {
  name: string
  ok: boolean
  error?: string
}

export interface StorageProbeResult {
  ok: boolean
  reason?: string
  message?: string
  fix?: StorageFix
  steps: StorageProbeStep[]
}

export interface LogArchivePolicy {
  id: string
  app_name: string
  target_id: string
  enabled: boolean
  interval: string
  interval_seconds: number
  retention_days: number
  last_run_at?: string
  last_success_at?: string
  last_error?: string
  created_at: string
}

export interface SetLogArchivePolicyRequest {
  app_name: string
  target_id: string
  interval: string
  retention_days: number
  enabled: boolean
}

export type LogArchiveRunStatus = 'running' | 'succeeded' | 'failed'

export interface LogArchiveRun {
  id: string
  app_name: string
  target_id: string
  kind: 'scheduled' | 'manual'
  from: string
  to: string
  status: LogArchiveRunStatus
  objects: number
  lines: number
  bytes: number
  error?: string
  started_at: string
  finished_at?: string
}

export interface LogArchiveDumpRequest {
  app_name: string
  target_id: string
  from: string
  to: string
}

export interface LogArchiveObject {
  key: string
  size: number
  last_modified: string
}

export interface LogArchiveObjectsPage {
  objects: LogArchiveObject[]
  next?: string
}

export type BuildCacheMode = 'min' | 'max'

// Matches internal/api/build_cache.go. No credentials, ever.
export interface BuildCacheSetting {
  app_name: string
  target_id: string
  enabled: boolean
  mode: BuildCacheMode
  key_prefix?: string
  last_build_at?: string
  last_result?: string
  last_warning?: string
  last_cleared_at?: string
  updated_at: string
}

export interface SetBuildCacheRequest {
  app_name: string
  target_id: string
  mode: BuildCacheMode
  enabled: boolean
}

export interface BuildCacheStats {
  prefix: string
  objects: number
  bytes: number
  last_modified?: string
  truncated: boolean
}

export interface BuildCacheClearResult {
  deleted: number
  more: boolean
}
