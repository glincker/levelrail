export const TRACE_WINDOWS = ['15', '60', '360', '1440'] as const
export const DEFAULT_WINDOW = '60'

export interface TracesSearch {
  window?: (typeof TRACE_WINDOWS)[number]
  errors?: boolean
  min?: number
  trace?: string
}

export function parseTracesSearch(raw: Record<string, unknown>): TracesSearch {
  const out: TracesSearch = {}
  const w = typeof raw.window === 'string' ? raw.window : ''
  const found = TRACE_WINDOWS.find((x) => x === w)
  if (found && found !== DEFAULT_WINDOW) out.window = found
  if (raw.errors === true || raw.errors === 'true') out.errors = true
  const min = Number(raw.min)
  if (Number.isFinite(min) && min > 0) out.min = Math.floor(min)
  if (typeof raw.trace === 'string' && raw.trace !== '') out.trace = raw.trace
  return out
}

// ref: 23e3a4904e49
