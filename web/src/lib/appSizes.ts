export interface AppSize {
  /** The preset name on the server. */
  id: string
  memoryMiB: number
  cpus: number
}

export const DEFAULT_APP_SIZE: AppSize = {
  id: 'medium',
  memoryMiB: 512,
  cpus: 0.5,
}

/** Stand-ins when the server list cannot be read. Every field stays editable. */
export const APP_SIZES: readonly AppSize[] = [
  { id: 'small', memoryMiB: 256, cpus: 0.25 },
  DEFAULT_APP_SIZE,
  { id: 'large', memoryMiB: 1024, cpus: 1 },
]

const SIZE_LABEL_KEYS = {
  small: 'sizes.small',
  medium: 'sizes.medium',
  large: 'sizes.large',
  xlarge: 'sizes.xlarge',
} as const

/** The locale key for a built-in name; null for one an operator made up. */
export function sizeLabelKey(id: string) {
  return Object.hasOwn(SIZE_LABEL_KEYS, id)
    ? SIZE_LABEL_KEYS[id as keyof typeof SIZE_LABEL_KEYS]
    : null
}

export function sizesFromPresets(body: unknown): AppSize[] {
  const presets = (body as { presets?: unknown } | null)?.presets
  if (!Array.isArray(presets)) return []
  return (presets as { name: string; cpu: number; memory_bytes: number }[]).map(
    (p) => ({
      id: p.name,
      memoryMiB: Math.round(p.memory_bytes / 1_048_576),
      cpus: p.cpu,
    }),
  )
}
