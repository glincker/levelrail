import type { DataExportKind } from '../types/dataExport'
import { isLogKind, isMetricsKind, LEVELS } from './dataExportForm'

export type ExportPresetId =
  | 'allLogs'
  | 'warnings'
  | 'errors'
  | 'standard'
  | 'fine'
  | 'light'
  | 'live'
  | 'history'

export interface ExportPreset {
  id: ExportPresetId
  level?: (typeof LEVELS)[number]
  /** Seconds as typed in the field; empty means the server default. */
  interval?: string
  backfill?: boolean
}

const LOG_PRESETS: readonly ExportPreset[] = [
  { id: 'allLogs', level: 'any' },
  { id: 'warnings', level: 'warn' },
  { id: 'errors', level: 'error' },
]

const METRICS_PRESETS: readonly ExportPreset[] = [
  { id: 'standard', interval: '' },
  { id: 'fine', interval: '15' },
  { id: 'light', interval: '300' },
]

const AUDIT_PRESETS: readonly ExportPreset[] = [
  { id: 'live', backfill: false },
  { id: 'history', backfill: true },
]

/** The first entry is the recommended one and equals the form's untouched defaults. */
export function exportPresetsFor(
  kind: DataExportKind,
): readonly ExportPreset[] {
  if (isLogKind(kind)) return LOG_PRESETS
  if (isMetricsKind(kind)) return METRICS_PRESETS
  if (kind.startsWith('audit_')) return AUDIT_PRESETS
  return []
}

export function matchExportPreset(
  kind: DataExportKind,
  state: {
    level: (typeof LEVELS)[number]
    interval: string
    backfill: boolean
  },
): ExportPresetId | null {
  const hit = exportPresetsFor(kind).find((p) => {
    if (p.level !== undefined) return p.level === state.level
    if (p.interval !== undefined)
      return (state.interval === '60' ? '' : state.interval) === p.interval
    return p.backfill === state.backfill
  })
  return hit?.id ?? null
}

// ref: 2a0b9aec5832
