import type { IacItemResult, IacPlan } from '../queries/iac'

export type TimeMachineOp = 'added' | 'changed' | 'removed'

export interface SnapshotCause {
  actor: string
  method: string
  path: string
  count: number
}

export interface SnapshotChangeItem {
  op: TimeMachineOp
  kind: string
  name: string
}

export interface Snapshot {
  id: number
  at: string
  label?: string
  pinned: boolean
  causes?: SnapshotCause[] | null
  counts?: Record<string, number> | null
  changes: {
    added: number
    changed: number
    removed: number
    /** Capped by the server; the three numbers are complete. */
    items?: SnapshotChangeItem[] | null
  }
  warnings?: string[] | null
}

export interface SnapshotPage {
  enabled: boolean
  keep_days: number
  items: Snapshot[]
  next_before?: number | null
  last_error?: { at: string; message: string } | null
}

export interface SnapshotDiffItem extends SnapshotChangeItem {
  fields?: { path: string; op?: string; old?: string; new?: string }[] | null
}

export interface SnapshotDiff {
  items?: SnapshotDiffItem[] | null
  warnings?: string[] | null
}

export interface ResourceRef {
  kind: string
  name: string
}

export interface RestoreRequest {
  snapshotId: number
  /** Empty means everything. */
  resources: ResourceRef[]
}

export interface RestoreNote extends ResourceRef {
  code: string
  detail?: string
}

export interface RestorePlan {
  plan: IacPlan
  notes?: RestoreNote[] | null
  created_since?: ResourceRef[] | null
}

export interface RestoreResult {
  results: IacItemResult[]
  applied: number
  failed: number
  skipped: number
  before_snapshot_id?: number
  /** Deleted resources the restore brought back with their data. */
  undone?: ResourceRef[] | null
}

// ref: a20edfd3e8f3
