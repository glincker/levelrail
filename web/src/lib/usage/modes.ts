// The one list of usage modes in the web; internal/runtimesettings holds the Go twin.
export const MODES = ['server', 'home', 'hybrid', 'computer'] as const
export type UsageMode = (typeof MODES)[number]

export const LEGACY_MODES = [
  'laptop',
  'homelab',
  'vps-single',
  'vps-multi',
  'team-k8s',
  'iac',
] as const

export const DEFAULT_MODE: UsageMode = 'hybrid'

export function isUsageMode(v: unknown): v is UsageMode {
  return typeof v === 'string' && (MODES as readonly string[]).includes(v)
}

/** Any value a server may hold, including legacy ones. */
export function isStoredMode(v: unknown): v is string {
  return (
    isUsageMode(v) ||
    (typeof v === 'string' && (LEGACY_MODES as readonly string[]).includes(v))
  )
}

/** Empty, unknown and legacy values all rank like the default. */
export function normalizeMode(v: unknown): UsageMode {
  return isUsageMode(v) ? v : DEFAULT_MODE
}

// Applied only for `computer`, and only to settings nobody has stored.
export const LOW_RESOURCE_SETTINGS: Readonly<Record<string, string>> = {
  'footprint.memlimit_percent': '75',
  'footprint.gc_percent': '40',
  'build.max_parallel': '1',
  'containers.log_max_size_mb': '10',
  'containers.log_max_files': '3',
}

// ref: bea70ef8593b
