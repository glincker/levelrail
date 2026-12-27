import { afterEach, describe, expect, it, vi } from 'vitest'
import type { CoverageRow } from '../../types/backupCoverage'
import {
  DRILL_MAX_ATTEMPTS,
  startDrills,
} from '../../queries/restoreDrillBatch'
import { proofTiles } from './proofTiles'

const now = Date.parse('2026-12-20T12:00:00Z')

function row(name: string, extra: Partial<CoverageRow> = {}): CoverageRow {
  return {
    kind: 'database',
    name,
    state: 'unverified',
    primary_action: 'restore',
    total_bytes: 1,
    backup_count: 1,
    encrypted: false,
    ...extra,
  }
}

describe('proofTiles', () => {
  it('orders the least restorable first and skips scratch', () => {
    const tiles = proofTiles(
      [
        row('ok', {
          last_drill_at: new Date(now - 3_600_000).toISOString(),
          last_drill_status: 'passed',
        }),
        row('local', { target_id: 't1' }),
        row('new'),
        row('empty', { backup_count: 0 }),
        row('tmp', { scratch: true }),
      ],
      new Set(['t1']),
      now,
    )
    expect(tiles.map((x) => [x.label, x.state])).toEqual([
      ['empty', 'no_backup'],
      ['new', 'never'],
      ['local', 'off_server'],
      ['ok', 'fresh'],
    ])
  })
})

describe('startDrills', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  function stub(statuses: number[]) {
    const fetch = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ id: 'd', error: 'nope' }), {
          status: statuses.shift() ?? 202,
        }),
      ),
    )
    vi.stubGlobal('fetch', fetch)
    return fetch
  }

  it('keeps going past a busy backup', async () => {
    const fetch = stub([409, 202])
    const result = await startDrills(['a', 'b'])
    expect(result.started).toBe(1)
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('waits for a free slot and starts every backup', async () => {
    vi.useFakeTimers()
    const fetch = stub([202, 429, 429, 202, 202])
    const pending = startDrills(['a', 'b', 'c'])
    await vi.runAllTimersAsync()
    await expect(pending).resolves.toEqual({
      started: 3,
      total: 3,
      error: undefined,
    })
    expect(fetch).toHaveBeenCalledTimes(5)
  })

  it('gives up on one backup after the bound and moves on', async () => {
    vi.useFakeTimers()
    const fetch = stub(Array<number>(DRILL_MAX_ATTEMPTS).fill(429))
    const pending = startDrills(['a', 'b'])
    await vi.runAllTimersAsync()
    const result = await pending
    expect(result.started).toBe(1)
    expect(result.error).toBeDefined()
    expect(fetch).toHaveBeenCalledTimes(DRILL_MAX_ATTEMPTS + 1)
  })
})
