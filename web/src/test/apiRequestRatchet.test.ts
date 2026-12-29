import { describe, expect, it } from 'vitest'

// New query code uses apiRequest. Lower this as blocks are converted, never raise it.
const BASELINE = 824

const sources = import.meta.glob<string>(
  ['../queries/**/*.{ts,tsx}', '!../queries/**/*.test.{ts,tsx}'],
  { query: '?raw', import: 'default', eager: true },
)

describe('apiRequest ratchet', () => {
  it('does not add hand-written ApiError blocks in queries', () => {
    const files = Object.values(sources)
    expect(files.length).toBeGreaterThan(0)
    const count = files.reduce(
      (n, src) => n + (src.match(/new ApiError\(/g)?.length ?? 0),
      0,
    )
    expect(count).toBeLessThanOrEqual(BASELINE)
  })
})
