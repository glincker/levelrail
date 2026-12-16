export interface CronPreset {
  id: string
  cron: string
}

// Cadences offered as one-click cards; each stays editable under Advanced.
export const BACKUP_CRON_PRESETS: readonly CronPreset[] = [
  { id: 'nightly', cron: '0 3 * * *' },
  { id: 'sixHours', cron: '0 */6 * * *' },
  { id: 'weekly', cron: '0 3 * * 0' },
]

export const JOB_CRON_PRESETS: readonly CronPreset[] = [
  { id: 'every15', cron: '*/15 * * * *' },
  { id: 'hourly', cron: '0 * * * *' },
  { id: 'nightly', cron: '0 3 * * *' },
  { id: 'weekly', cron: '0 3 * * 0' },
]

export const CUSTOM_PRESET_ID = 'custom'

/** presetIdFor returns the preset whose cron equals the given one, else the custom id. */
export function presetIdFor(
  cron: string,
  presets: readonly CronPreset[],
): string {
  const norm = cron.trim().replace(/\s+/g, ' ')
  return presets.find((p) => p.cron === norm)?.id ?? CUSTOM_PRESET_ID
}

export interface RetentionPreset {
  id: string
  retain: string
  retainDays: string
}

export const RETENTION_PRESETS: readonly RetentionPreset[] = [
  { id: 'last7', retain: '7', retainDays: '0' },
  { id: 'last30', retain: '30', retainDays: '0' },
  { id: 'days30', retain: '0', retainDays: '30' },
  { id: 'all', retain: '0', retainDays: '0' },
]

export function retentionIdFor(retain: string, retainDays: string): string {
  const hit = RETENTION_PRESETS.find(
    (p) => p.retain === retain.trim() && p.retainDays === retainDays.trim(),
  )
  return hit?.id ?? CUSTOM_PRESET_ID
}

// ref: 0b1e2f171b0f
