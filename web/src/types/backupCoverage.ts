import type { BackupDay } from '../queries/databaseInsights'

export type CoverageState =
  'verified' | 'unverified' | 'never_ran' | 'failing' | 'unprotected'

export type CoverageAction = 'protect' | 'backup_now' | 'restore'

export interface CoverageRow {
  kind: 'database' | 'volume'
  app_name?: string
  name: string
  scratch?: boolean
  state: CoverageState
  reason?: string
  primary_action: CoverageAction
  schedule?: string
  target_id?: string
  next_run?: string
  last_backup_at?: string
  last_backup_id?: string
  last_verified_at?: string
  total_bytes: number
  backup_count: number
  encrypted: boolean
  protection_level?: string
  last_drill_at?: string
  last_drill_status?: 'passed' | 'failed'
  copies?: number
  places?: CoveragePlace[]
  proof_state?: CoverageProofState
  /** Apps attached to a database row. */
  proof_apps?: string[]
  /** Database rows only. */
  engine?: string
  /** Per day attempt counts, only when asked for with ?days. */
  days?: BackupDay[]
}

/** not_applicable marks data whose targets a restore test cannot read back. */
export type CoverageProofState =
  'failing' | 'never' | 'stale' | 'proven' | 'not_applicable'

export interface CoveragePlace {
  target_id: string
  role: 'primary' | 'second'
  status: 'pending' | 'copying' | 'succeeded' | 'failed'
}

export interface CoverageSummary {
  single_copy?: number
  total: number
  protected: number
  verified: number
  unverified: number
  never_ran: number
  failing: number
  unprotected: number
  scratch: number
  storage_bytes: number
  last_verified_restore?: string
  next_run?: string
}

export interface CoverageTarget {
  id: string
  name: string
  provider: string
}

export interface BackupDefaults {
  schedule: string
  retain: number
  retain_days: number
}

export interface CoverageEncryption {
  enabled: boolean
  recipient?: string
  codec?: string
  key_stored_off_box: boolean
  acknowledged_at?: string
}

export interface CoverageGap {
  kind: 'control_plane' | 'database' | 'external_app'
  name?: string
  reason:
    | 'off'
    | 'not_configured'
    | 'same_disk'
    | 'failing'
    | 'engine_unsupported'
    | 'unmanaged'
  action: 'enable' | 'setup' | 'review' | 'none'
}

export interface BackupCoverage {
  gaps?: CoverageGap[]
  same_disk?: boolean
  summary: CoverageSummary
  resources: CoverageRow[]
  targets: CoverageTarget[]
  defaults: BackupDefaults
  encryption: CoverageEncryption
  repository_problems?: {
    target_id: string
    error: string
    checked_at: string
  }[]
}

export interface ProtectPlanItem {
  kind: 'database' | 'volume'
  app_name?: string
  name: string
  scratch?: boolean
}

export interface ProtectAllRequest {
  target_id: string
  schedule?: string
  retain?: number
  retain_days?: number
  include_scratch?: boolean
  /** Narrows the plan to these resources, for one row's Protect. */
  only?: ProtectPlanItem[]
  apply: boolean
}

export interface ProtectAllResponse {
  applied: boolean
  target_id: string
  schedule: string
  retain: number
  retain_days: number
  plan: ProtectPlanItem[]
  done?: ProtectPlanItem[]
  failed?: (ProtectPlanItem & { error: string })[]
}

export interface StorageOrphan {
  id: string
  name: string
  size_bytes?: number
  created_at?: string
  age_days?: number
  belonged_to: {
    kind: string
    app_name?: string
    name?: string
    role: string
  }
  backup_count: number
  last_backup?: { id: string; at: string; size_bytes: number }
}

export interface StorageOrphans {
  orphans: StorageOrphan[]
  total_bytes: number
  threshold_bytes: number
}

export interface BackupPostureSummary {
  total: number
  ok: number
  over_target: number
  no_data: number
  unprotected: number
  worst_rpo_seconds?: number
  worst_rto_seconds?: number
}

export interface BackupPostureResource {
  kind: string
  app_name?: string
  name: string
  state: string
  rpo_seconds?: number
  rto_seconds?: number
  target_rpo_seconds?: number
  target_rto_seconds?: number
  rpo_over_target?: boolean
  rto_over_target?: boolean
}

export interface BackupPosture {
  resources?: BackupPostureResource[]
  generated_at: string
  summary: BackupPostureSummary
  restore_bytes_per_second: number
  target_rpo_hours: number
  target_rto_minutes: number
}
