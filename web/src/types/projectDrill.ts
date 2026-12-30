export type DrillKind = 'app' | 'database' | 'volume'
export type DrillStatus =
  'running' | 'passed' | 'failed' | 'cancelled' | 'interrupted'
export type DrillItemState =
  'waiting' | 'running' | 'proven' | 'failed' | 'not_proven'

export interface DrillPlanItem {
  kind: DrillKind
  name: string
  method: 'rehearsal' | 'backup_drill' | null
  will_prove: boolean
  reason_code?: string
  /** Linked database of an app item, when found and visible to the caller. */
  database?: string
  backup_at: string | null
  expected_seconds: number | null
}

export interface DrillPlan {
  items: DrillPlanItem[]
  disk_needed_bytes: number | null
  can_start: boolean
  blocked_reason?: string
}

// Every number that may be null is unknown, never zero.
export interface DrillSummary {
  id: string
  status: DrillStatus
  trigger: 'manual' | 'schedule'
  started_by: string
  started_at: string
  finished_at: string | null
  proven: number
  failed: number
  not_proven: number
  measured_seconds: number | null
  data_age_seconds: number | null
}

export interface DrillItem {
  kind: DrillKind
  name: string
  state: DrillItemState
  reason_code?: string
  run_id?: string
  restore_seconds: number | null
  start_seconds: number | null
  backup_at: string | null
}

export interface Drill extends DrillSummary {
  items: DrillItem[]
}

export interface DrillSchedule {
  every: string
  every_hours: number
  next_due_at: string | null
  last_error?: string
}

// ref: 3afdf4636bd9
