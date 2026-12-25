export const FLEET_STATUSES = ['open', 'resolved', 'ignored', 'all'] as const
export const FLEET_WINDOWS = ['1', '24', '168', '720'] as const
export const FLEET_SHOW = ['new', 'returned'] as const

export interface ErrorsFleetSearch {
  status?: (typeof FLEET_STATUSES)[number]
  window?: (typeof FLEET_WINDOWS)[number]
  only?: (typeof FLEET_SHOW)[number]
  q?: string
  app?: string
  project?: string
}

// Numbers too: the router JSON-decodes values, so `window=168` arrives as 168.
function text(value: unknown): string {
  return typeof value === 'string' || typeof value === 'number'
    ? String(value)
    : ''
}

export function parseErrorsFleetSearch(
  raw: Record<string, unknown>,
): ErrorsFleetSearch {
  const out: ErrorsFleetSearch = {}
  const status = FLEET_STATUSES.find((s) => s === raw.status)
  if (status && status !== 'open') out.status = status
  const win = FLEET_WINDOWS.find((w) => w === text(raw.window))
  if (win) out.window = win
  const only = FLEET_SHOW.find((s) => s === raw.only)
  if (only) out.only = only
  for (const key of ['q', 'app', 'project'] as const) {
    if (text(raw[key])) out[key] = text(raw[key])
  }
  return out
}

// ref: 78f36a874d57
