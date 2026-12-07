// Server-set delay, announced on the change stream ping; the default keeps the hint working before the first ping.
const DEFAULT_MS = Number(import.meta.env.VITE_SLOW_LOAD_HINT_MS ?? 6000)
const MIN_MS = 1000
const MAX_MS = 60_000

let slowMs = DEFAULT_MS

export function getSlowLoadHintMs(): number {
  return slowMs
}

export function setSlowLoadHintMs(raw: unknown): void {
  if (typeof raw === 'number' && raw >= MIN_MS && raw <= MAX_MS) slowMs = raw
}

/** Reads slow_ms from a stream ping and keeps it when valid. */
export function applyPingSlowMs(data: string): void {
  try {
    const v = JSON.parse(data) as { slow_ms?: unknown } | null
    setSlowLoadHintMs(v?.slow_ms)
  } catch {
    // A malformed ping keeps the last known delay.
  }
}

// ref: 260c4d87e972
