// The URL search of the recover page, apart from the run logic so first load stays small.
export const WINDOWS = ['1h', '6h', '24h', '3d', 'custom'] as const
export type RecoveryWindow = (typeof WINDOWS)[number]

export interface RecoverySearch {
  window?: RecoveryWindow
  since?: string
  until?: string
  app?: string
}

const text = (v: unknown) => (typeof v === 'string' && v ? v : undefined)

export function parseSearch(raw: Record<string, unknown>): RecoverySearch {
  const window = WINDOWS.find((w) => w === raw.window)
  const custom = window === 'custom'
  return {
    window,
    since: custom ? text(raw.since) : undefined,
    until: custom ? text(raw.until) : undefined,
    app: text(raw.app),
  }
}

// ref: ed9ca7a61c14
