import type { AlertRuleFormInput } from './alertRuleForm'

export type AlertPresetId =
  'crashloop' | 'high_cpu' | 'oom_killed' | 'deploy_failed' | 'node_disk_space'

export const CUSTOM_PRESET_ID = 'custom'

// Only fields that define the preset: anything else stays as the user left it.
export interface AlertPreset {
  id: AlertPresetId
  values: Partial<AlertRuleFormInput>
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
  { id: 'oom_killed', values: { kind: 'oom_killed' } },
  { id: 'deploy_failed', values: { kind: 'deploy_failed' } },
  { id: 'node_disk_space', values: { kind: 'node_disk_space' } },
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
    if (entries.every(([key, value]) => String(current[key]) === String(value)))
      return preset.id
  }
  return CUSTOM_PRESET_ID
}

// ref: 78ed4ef81082
