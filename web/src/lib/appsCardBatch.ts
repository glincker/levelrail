// Cards mount in batches so a very large install never builds thousands of nodes at once.
const DEFAULT_CARD_BATCH = 60

function parseBatch(raw: unknown): number {
  const n = Math.floor(Number(raw))
  return Number.isFinite(n) && n >= 1 ? n : DEFAULT_CARD_BATCH
}

export const CARD_BATCH = parseBatch(import.meta.env.VITE_APPS_CARD_BATCH)

// ref: 6ac05a06276f
