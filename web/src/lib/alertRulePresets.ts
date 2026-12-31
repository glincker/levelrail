import type { AlertRuleFormInput } from './alertRuleForm'

export type AlertPresetId =
  | 'crashloop'
  | 'high_cpu'
  | 'db_size'
  | 'oom_killed'
  | 'deploy_failed'
  | 'node_disk_space'
  | 'replica_lag'
  | 'backup_duration'

export const CUSTOM_PRESET_ID = 'custom'
/** Followed by the database name: one size series per database. */
export const DB_SIZE_METRIC_PREFIX = 'db_size_bytes.'

// Only fields that define the preset: anything else stays as the user left it.
export interface AlertPreset {
  id: AlertPresetId
  values: Partial<AlertRuleFormInput>
  /** The metric is completed per database, so it is matched by prefix. */
  metricPrefix?: string
}

export const ALERT_PRESETS: AlertPreset[] = [
  {
    id: 'crashloop',
    values: {
      kind: 'crashloop',
      restartCountThreshold: 3,
      restartWindow: '5m',
    },
  },
  {
    id: 'high_cpu',
    values: {
      kind: 'threshold',
      metric: 'cpu_percent',
      comparator: '>',
      threshold: 80,
      forDuration: '5m',
    },
  },
  {
    id: 'db_size',
    metricPrefix: DB_SIZE_METRIC_PREFIX,
    values: {
      kind: 'threshold',
      comparator: '>',
      threshold: 10 * 1024 ** 3,
      forDuration: '5m',
    },
  },
  { id: 'oom_killed', values: { kind: 'oom_killed' } },
  { id: 'deploy_failed', values: { kind: 'deploy_failed' } },
  { id: 'node_disk_space', values: { kind: 'node_disk_space' } },
  { id: 'replica_lag', values: { kind: 'replica_lag' } },
  { id: 'backup_duration', values: { kind: 'backup_duration' } },
]

type PresetFields = Pick<
  AlertRuleFormInput,
  | 'kind'
  | 'metric'
  | 'comparator'
  | 'threshold'
  | 'forDuration'
  | 'restartCountThreshold'
  | 'restartWindow'
>

// Returns the preset whose defining fields all equal the form, else custom.
export function matchAlertPreset(current: PresetFields): string {
  for (const preset of ALERT_PRESETS) {
    const entries = Object.entries(preset.values) as [
      keyof PresetFields,
      PresetFields[keyof PresetFields],
    ][]
    if (
      preset.metricPrefix &&
      !String(current.metric).startsWith(preset.metricPrefix)
    )
      continue
    if (entries.every(([key, value]) => String(current[key]) === String(value)))
      return preset.id
  }
  return CUSTOM_PRESET_ID
}

// ref: 78ed4ef81082
