import type { Tone } from '@/components/kit'
import type { AppListEntry } from '../types/appDetail'
import { isAsleepStatus } from './appStatus'

export const VARIANT_TONE: Record<AppListEntry['status']['variant'], Tone> = {
  success: 'success',
  destructive: 'danger',
  muted: 'neutral',
}

/** statusTone keeps a sleeping app apart from a stopped (neutral) one. */
export function statusTone(status: AppListEntry['status']): Tone {
  return isAsleepStatus(status) ? 'info' : VARIANT_TONE[status.variant]
}

const TONE_ORDER: Tone[] = ['danger', 'neutral', 'success']

/** sortApps puts broken apps first so the list doubles as a health overview. */
export function sortApps(apps: AppListEntry[]): AppListEntry[] {
  const rank = (a: AppListEntry) =>
    TONE_ORDER.indexOf(VARIANT_TONE[a.status.variant])
  return [...apps].sort(
    (a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name),
  )
}
