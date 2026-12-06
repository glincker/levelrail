import type { RuntimeSetting } from '../types/runtimeSettings'

// Built-in CPU alert ids (internal/alerting/defaults.go) and their live settings.
export const CPU_ALERT_SETTINGS = {
  'cpu-host': {
    percent: 'alerts.cpu_host_percent',
    minutes: 'alerts.cpu_host_minutes',
  },
  'cpu-steal': {
    percent: 'alerts.cpu_steal_percent',
    minutes: 'alerts.cpu_steal_minutes',
  },
  'cpu-container': {
    percent: 'alerts.cpu_container_percent',
    minutes: 'alerts.cpu_container_minutes',
  },
  'cpu-platform': {
    percent: 'alerts.cpu_platform_percent',
    minutes: 'alerts.cpu_platform_minutes',
  },
} as const

export const CPU_ALERT_SETTING_KEYS: readonly string[] = Object.values(
  CPU_ALERT_SETTINGS,
).flatMap((s) => [s.percent, s.minutes])

export type CpuAlertId = keyof typeof CPU_ALERT_SETTINGS

export function isCpuAlertId(id: string): id is CpuAlertId {
  return id in CPU_ALERT_SETTINGS
}

// undefined means unknown (not loaded or not allowed), never zero.
export function settingNumber(
  settings: readonly RuntimeSetting[] | undefined,
  key: string,
): number | undefined {
  const raw = settings?.find((s) => s.key === key)?.value
  if (raw === undefined || raw === '') return undefined
  const n = Number(raw)
  return Number.isFinite(n) ? n : undefined
}

export function formatCpuPercent(value: number | undefined): string | null {
  return value === undefined ? null : `${value.toFixed(1)}%`
}

// ref: 86ccb91d7304
