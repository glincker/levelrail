export const ERROR_STATUSES = ['all', 'open', 'resolved', 'ignored'] as const
export const ERROR_WINDOWS = ['1', '24', '168', '720'] as const
export const DEFAULT_ERROR_STATUS = 'open'
export const DEFAULT_ERROR_WINDOW = '24'

export interface ErrorsSearch {
  status?: (typeof ERROR_STATUSES)[number]
  window?: (typeof ERROR_WINDOWS)[number]
  q?: string
  issue?: string
}

// Numbers too: the router JSON-decodes values, so `window=168` arrives as 168.
function text(value: unknown): string {
  return typeof value === 'string' || typeof value === 'number'
    ? String(value)
    : ''
}

export function parseErrorsSearch(raw: Record<string, unknown>): ErrorsSearch {
  const out: ErrorsSearch = {}
  const status = ERROR_STATUSES.find((s) => s === raw.status)
  if (status && status !== DEFAULT_ERROR_STATUS) out.status = status
  const win = ERROR_WINDOWS.find((w) => w === text(raw.window))
  if (win && win !== DEFAULT_ERROR_WINDOW) out.window = win
  if (text(raw.q)) out.q = text(raw.q)
  if (text(raw.issue)) out.issue = text(raw.issue)
  return out
}
