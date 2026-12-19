export const SERVICE_MAP_WINDOWS = ['15m', '1h', '6h', '24h'] as const

export type ServiceMapWindow = (typeof SERVICE_MAP_WINDOWS)[number]

export interface ServiceMapEdge {
  from: string
  to: string
  calls: number
  errors: number
  error_share: number
  p50_ms?: number
  p95_ms: number
  state: 'ok' | 'errors' | 'unknown'
}

export interface ServiceMap {
  window_seconds: number
  span_limit: number
  truncated: boolean
  edges: ServiceMapEdge[]
}

export function parseServiceMapSearch(search: Record<string, unknown>): {
  window?: ServiceMapWindow
} {
  const found = SERVICE_MAP_WINDOWS.find((w) => w === search.window)
  return found && found !== '1h' ? { window: found } : {}
}

// ref: f6cd5aec63cd
