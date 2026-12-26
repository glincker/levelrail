import { describe, expect, it, vi } from 'vitest'
import { ApiError } from './apiError'
import {
  parseSearch,
  queryOf,
  rerunRequest,
  rowKey,
  runRecovery,
  tickedByDefault,
  unread,
  type ItemResult,
  type Recovery,
  type RecoveryItem,
  type RecoveryRequests,
} from './outageRecovery'

const item = (over: Partial<RecoveryItem> = {}): RecoveryItem => ({
  kind: 'function',
  id: 'i1',
  app: 'fn',
  name: 'fn',
  status: 'dead',
  failed_at: '2026-01-01T00:00:00Z',
  failure: 'boom',
  failures: 1,
  can_rerun: true,
  side_effects: ['sends_call'],
  ...over,
})

const page = (items: RecoveryItem[], more = false): Recovery => ({
  since: 's',
  until: 'u',
  generated_at: 'g',
  failed: items.length,
  can_rerun: items.length,
  not_checked: [],
  kinds: [{ kind: 'function', state: 'ok', more, items }],
})

async function run(
  items: RecoveryItem[],
  requests: RecoveryRequests,
  shouldStop: () => boolean = () => false,
) {
  const results: Record<string, ItemResult> = {}
  const stopped = await runRecovery(items, {
    window: { since: 's', until: 'u' },
    requests,
    shouldStop,
    onResult: (key, result) => {
      results[key] = result
    },
  })
  return { results, stopped }
}

const two = [item(), item({ id: 'i2' })]

describe('outage recovery plan', () => {
  it('never ticks picks, silent pipelines, deploys or unknown effects', () => {
    const pipeline = item({ kind: 'pipeline', side_effects: ['runs_command'] })
    expect(tickedByDefault(item())).toBe(true)
    expect(tickedByDefault(pipeline)).toBe(false)
    expect(tickedByDefault({ ...pipeline, needs_pick: false })).toBe(true)
    expect(tickedByDefault(item({ needs_pick: true }))).toBe(false)
    expect(tickedByDefault(item({ side_effects: ['deploys'] }))).toBe(false)
    expect(tickedByDefault(item({ side_effects: ['starts_pipelines'] }))).toBe(
      false,
    )
    expect(
      tickedByDefault(item({ side_effects: ['other' as 'deploys'] })),
    ).toBe(false)
    expect(tickedByDefault(item({ blocked: 'running' }))).toBe(false)
  })

  it('keys and reruns a compose service backup by its service', () => {
    const svc = item({
      kind: 'backup',
      app: 'a',
      service: 'db',
      volume: 'v',
      target_id: 't',
    })
    expect(rowKey(svc)).toBe('backup:a/compose/db')
    expect(rerunRequest(svc)).toEqual({
      path: '/api/v1/apps/a/compose-db-services/db/backups',
      body: { target_id: 't' },
    })
  })

  it('reruns control plane and mail backups on their own routes', () => {
    const cp = item({ kind: 'control_plane', id: 'offbox', app: undefined })
    expect(rerunRequest(cp)).toEqual({
      path: '/api/v1/system/control-plane-dr/run',
    })
    expect(rerunRequest({ ...cp, id: 'local' })).toEqual({
      path: '/api/v1/system/backups',
    })
    expect(rerunRequest(item({ kind: 'mail', app: 'mail' }))).toEqual({
      path: '/api/v1/mail/backups',
      body: { app: 'mail' },
    })
  })

  it('reads the window from the URL', () => {
    expect(queryOf(parseSearch({}))?.since).toBe('24h')
    expect(queryOf(parseSearch({ window: 'custom' }))).toBeNull()
    expect(parseSearch({ window: '1h', since: 'x' }).since).toBeUndefined()
  })

  it('names kinds that were not fully read', () => {
    const data = { ...page([], true), not_checked: ['job' as const] }
    expect(unread(data)).toEqual({
      notChecked: ['job'],
      noAccess: [],
      more: ['function'],
    })
  })
})

describe('outage recovery run', () => {
  it('sends in order, reading each item first', async () => {
    const calls: string[] = []
    await run(two, {
      read: () => {
        calls.push('read')
        return Promise.resolve(page(two))
      },
      send: (i) => {
        calls.push(i.id)
        return Promise.resolve()
      },
    })
    expect(calls).toEqual(['read', 'i1', 'read', 'i2'])
  })

  it.each([401, 429])('ends the run on %i', async (status) => {
    const send = vi.fn(() => Promise.reject(new ApiError(status, 'no')))
    const { results, stopped } = await run(two, {
      read: () => Promise.resolve(page(two)),
      send,
    })
    expect(send).toHaveBeenCalledTimes(1)
    expect(stopped).not.toBeNull()
    expect(results['function:i2']?.reason).toBe('stopped')
  })

  it('keeps going after a 403', async () => {
    const send = vi.fn(() => Promise.reject(new ApiError(403, 'no')))
    const { results } = await run(two, {
      read: () => Promise.resolve(page(two)),
      send,
    })
    expect(send).toHaveBeenCalledTimes(2)
    expect(results['function:i1']?.state).toBe('refused')
  })

  it.each([
    ['gone', page([]), 'started'],
    ['unchanged', page([item()]), 'unclear'],
    ['cut off', page([], true), 'unclear'],
    [
      'running',
      page([item({ can_rerun: false, blocked: 'running' })]),
      'started',
    ],
  ])('after a lost answer with the row %s', async (_, after, state) => {
    const read = vi
      .fn<RecoveryRequests['read']>()
      .mockResolvedValueOnce(page([item()]))
      .mockResolvedValueOnce(after)
    const send = vi.fn(() => Promise.reject(new TypeError('network')))
    const { results } = await run([item()], { read, send })
    expect(send).toHaveBeenCalledTimes(1)
    expect(results['function:i1']?.state).toBe(state)
  })

  it.each([
    ['gone', page([]), 'gone'],
    ['not listed in a cut list', page([], true), 'unchecked'],
    ['newly blocked', page([item({ blocked: 'disabled' })]), 'blocked'],
    ['now deploying', page([item({ side_effects: ['deploys'] })]), 'changed'],
  ])('does not send a row that is %s', async (_, now, reason) => {
    const send = vi.fn(() => Promise.resolve())
    const { results } = await run([item()], {
      read: () => Promise.resolve(now),
      send,
    })
    expect(send).not.toHaveBeenCalled()
    expect(results['function:i1']?.reason).toBe(reason)
  })

  it('reads an item again narrowed to its app', async () => {
    const read = vi.fn<RecoveryRequests['read']>(() =>
      Promise.resolve(page([item()])),
    )
    await run([item()], { read, send: () => Promise.resolve() })
    expect(read.mock.calls[0]?.[0]).toMatchObject({
      app: 'fn',
      kind: 'function',
    })
  })

  it('skips a picked row whose reasons changed', async () => {
    const planned = item({ needs_pick: true, pick_reasons: ['deploys'] })
    const now = { ...planned, pick_reasons: ['deploys', 'newer_deployment'] }
    const send = vi.fn(() => Promise.resolve())
    const { results } = await run([planned], {
      read: () => Promise.resolve(page([now])),
      send,
    })
    expect(send).not.toHaveBeenCalled()
    expect(results['function:i1']?.reason).toBe('changed')
  })

  it('sends nothing once stopped', async () => {
    const send = vi.fn(() => Promise.resolve())
    await run(two, { read: () => Promise.resolve(page(two)), send }, () => true)
    expect(send).not.toHaveBeenCalled()
  })
})
