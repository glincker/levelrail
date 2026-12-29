// Wire types for GET /api/v1/apps/{name}/container-changes
// (internal/api/app_container_changes.go).
export type ContainerChangesStatus =
  'suspicious' | 'incomplete' | 'nothing_flagged'

export interface ContainerChangeEntry {
  path: string
  kind: 'added' | 'modified' | 'deleted'
  suspicious: boolean
  reasons: string[]
}

export interface ContainerChangesReport {
  id: string
  name: string
  total: number
  suspicious: number
  noise: number
  omitted: number
  unchecked: number
  truncated: boolean
  entries: ContainerChangeEntry[]
}

export interface AppContainerChanges {
  app: string
  status: ContainerChangesStatus
  suspicious: number
  unchecked: number
  containers: ContainerChangesReport[]
  lockdown?: LockdownSuggestion
}

export interface LockdownState {
  revision: string
  read_only_rootfs: boolean | null
  tmpfs: string[] | null
  runtime_read_only?: boolean
}

export type LockdownRequest =
  { tmpfs: string[]; volumes: string[] } | { undo: LockdownState }

export interface LockdownResult {
  app: string
  previous?: LockdownState
}

export interface LockdownSuggestion {
  available: boolean
  reason?: 'too_young' | 'age_unknown'
  age_seconds: number
  min_age_seconds: number
  tmpfs: string[]
  volumes: string[]
  blocked: string[]
  truncated: boolean
}

// ref: e7f1c192a3c9
