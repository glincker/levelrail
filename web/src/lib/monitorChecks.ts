import type { MonitorHeaderCheck, MonitorJsonCheck } from '../types/monitor'

export interface CheckDraft {
  id: number
  key: string
  match: 'present' | 'equals'
  value: string
}

export function emptyCheck(id: number): CheckDraft {
  return { id, key: '', match: 'present', value: '' }
}

export function checkDrafts(
  checks: { key: string; equals?: string }[] | undefined,
): CheckDraft[] {
  return (checks ?? []).map((c, i) => ({
    id: i + 1,
    key: c.key,
    match: c.equals === undefined ? 'present' : 'equals',
    value: c.equals ?? '',
  }))
}

function equalsOf(d: CheckDraft): { equals?: string } {
  return d.match === 'equals' ? { equals: d.value } : {}
}

export function toJsonChecks(drafts: CheckDraft[]): MonitorJsonCheck[] {
  return drafts.map((d) => ({ path: d.key.trim(), ...equalsOf(d) }))
}

export function toHeaderChecks(drafts: CheckDraft[]): MonitorHeaderCheck[] {
  return drafts.map((d) => ({ name: d.key.trim(), ...equalsOf(d) }))
}

// ref: 41795c8bd92f
