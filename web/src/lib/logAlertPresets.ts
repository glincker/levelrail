export type LogAlertMode = 'count' | 'rate'
export type LogAlertPresetId = 'burst' | 'sustained' | 'first'

export interface LogAlertPreset {
  id: LogAlertPresetId
  mode: LogAlertMode
  threshold: number
  windowSeconds: number
  cooldownSeconds: number
}

// The first entry is the recommended one and matches the dialog's old defaults.
export const LOG_ALERT_PRESETS: readonly LogAlertPreset[] = [
  {
    id: 'burst',
    mode: 'count',
    threshold: 10,
    windowSeconds: 300,
    cooldownSeconds: 900,
  },
  {
    id: 'sustained',
    mode: 'rate',
    threshold: 5,
    windowSeconds: 900,
    cooldownSeconds: 3600,
  },
  {
    id: 'first',
    mode: 'count',
    threshold: 1,
    windowSeconds: 300,
    cooldownSeconds: 900,
  },
]

export function matchLogAlertPreset(v: {
  mode: LogAlertMode
  threshold: number
  windowSeconds: number
  cooldownSeconds: number
}): LogAlertPresetId | null {
  const hit = LOG_ALERT_PRESETS.find(
    (p) =>
      p.mode === v.mode &&
      p.threshold === v.threshold &&
      p.windowSeconds === v.windowSeconds &&
      p.cooldownSeconds === v.cooldownSeconds,
  )
  return hit?.id ?? null
}

// ref: 49c45a527ffe
