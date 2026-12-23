import type {
  AppRestoreToNodeItem,
  AppRestoreToNodeResponse,
} from '../../types/backupProtection'

export type RestoreItemState = AppRestoreToNodeItem['status'] | 'done'

export type RestoreRow = Omit<AppRestoreToNodeItem, 'status'> & {
  status: RestoreItemState
}

export interface RestoreRecord {
  id: string
  status: 'running' | 'succeeded' | 'failed'
  error?: string
}

/** A history row that is not written yet counts as still restoring. */
export function resolveRow(
  item: AppRestoreToNodeItem,
  records: RestoreRecord[] | undefined,
): RestoreRow {
  if (item.status !== 'started') return item
  const record = records?.find((r) => r.id === item.id)
  if (record?.status === 'succeeded') return { ...item, status: 'done' }
  if (record?.status === 'failed') {
    return { ...item, status: 'failed', reason: record.error }
  }
  return item
}

const STORAGE_KEY = 'levelrail.restoreRun'

// Keeps a running restore visible after the dialog or the tab is reloaded.
export function loadRestoreRun(): AppRestoreToNodeResponse | null {
  try {
    const raw = window.sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return null
    const run = JSON.parse(raw) as Partial<AppRestoreToNodeResponse>
    return run.app && Array.isArray(run.items)
      ? (run as AppRestoreToNodeResponse)
      : null
  } catch {
    return null
  }
}

export function saveRestoreRun(run: AppRestoreToNodeResponse | null): void {
  try {
    if (run) window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(run))
    else window.sessionStorage.removeItem(STORAGE_KEY)
  } catch {
    // Storage can be blocked; the dialog then only keeps the run while mounted.
  }
}
