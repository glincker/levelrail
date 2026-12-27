import type { BackupRecipe } from './backupProtection'

export type ReadinessVerdict = 'ready' | 'at_risk' | 'not_ready' | 'unknown'

export type ReadinessReasonCode =
  | 'no_backup'
  | 'no_schedule'
  | 'attempt_failed'
  | 'backup_time_unknown'
  | 'backup_stale'
  | 'drill_failed'
  | 'drill_unsupported'
  | 'never_verified'
  | 'verify_time_unknown'
  | 'verify_stale'
  | 'off_box_stale'
  | 'off_box_unknown'
  | 'no_off_box'
  | 'copy_failed'
  | 'copy_lagging'
  | 'key_unconfirmed'
  | 'attempt_stuck'

export interface ReadinessResource {
  kind: 'database' | 'volume'
  app_name?: string
  name: string
  verdict: ReadinessVerdict
  reasons: {
    code: ReadinessReasonCode
    verdict?: ReadinessVerdict
    text: string
  }[]
  loss_window_seconds?: number
  // RFC3339; absent when no such copy is known.
  latest_backup_at?: string
  off_box_backup_at?: string
  // Both omitted when unknown.
  local_loss_window_seconds?: number
  copy_lag_seconds?: number
}

export interface BackupReadiness {
  verdict: ReadinessVerdict
  thresholds: {
    max_backup_age_hours: number
    max_verify_age_hours: number
    max_copy_lag_hours: number
    max_running_hours: number
  }
  summary: {
    total: number
    ready: number
    at_risk: number
    not_ready: number
    unknown: number
    worst_loss_window_seconds?: number
    without_loss_window: number
  }
  resources: ReadinessResource[]
}

// ref: ab67aa068e5f

export type ProtectStatus =
  'planned' | 'created' | 'gap' | 'denied' | 'failed' | 'pending_approval'

export interface BackupProtectItem {
  action: 'schedule' | 'drill'
  kind: string
  app_name?: string
  name: string
  status: ProtectStatus
  reason?: string
  approval_id?: string
  recipe?: BackupRecipe
  recipe_status?: ProtectStatus
  recipe_reason?: string
}

/** A reviewed recipe, named by the fingerprint the plan showed. */
export interface ProtectRecipeChoice {
  app_name: string
  name: string
  fingerprint: string
}

export interface BackupProtectGap {
  kind?: string
  app_name?: string
  name?: string
  code: string
  text: string
}

export interface BackupProtectReport {
  applied: boolean
  target?: { id: string; name: string; location: string }
  schedule: string
  retain: number
  items: BackupProtectItem[]
  gaps: BackupProtectGap[]
}
