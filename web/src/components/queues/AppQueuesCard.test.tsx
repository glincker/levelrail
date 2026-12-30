import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '@/test/renderInRouter'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AppQueuesCard } from './AppQueuesCard'
import { queueInterval } from '../../queries/appQueues'
import type { QueueDatabase } from '../../types/appQueues'

const queue = {
  name: 'emails',
  prefix: 'bull',
  waiting: 412,
  active: 0,
  delayed: null,
  failed: 7,
  waiting_children: 0,
  kept_completed: 100,
  paused: false,
  oldest_waiting_seconds: 840,
  workers: null,
  status: 'not_processing',
}

function serve(databases: unknown[]) {
  const fetchMock = vi.fn((url: string) => {
    let body: unknown = { databases }
    if (url.includes('/processes')) body = { processes: [] }
    else if (url.includes('/failed'))
      body = {
        state: 'ok',
        details_hidden: false,
        jobs: [{ id: '9', name: 'send', reason: 'boom', attempts: null }],
      }
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const show = () =>
  renderInRouter(<AppQueuesCard appName="shop" />, createTestQueryClient())

const db = (over: object) => ({
  name: 'cache',
  engine: 'redis',
  state: 'ok',
  queues: [],
  ...over,
})

describe('AppQueuesCard', () => {
  it.each([
    ['no linked database', []],
    ['no queue and no problem', [db({})]],
    ['only an external cache', [db({ state: 'external' })]],
    ['only an unreachable database', [db({ state: 'unreachable' })]],
    ['a cut off scan with no queue', [db({ state: 'partial' })]],
  ])('shows nothing with %s', async (_name, databases) => {
    const fetchMock = serve(databases)
    await show()
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(screen.queryByText('Queues')).toBeNull()
  })

  it.each([
    ['partial', /Only part of the keys/],
    ['suspended', /suspended/],
    ['unreachable', /could not be reached/],
    ['unreadable', /could not be read/],
    ['something_new', /could not be read/],
    ['no_access', /do not have access/],
    ['external', /external database/],
  ])('says when a database is %s', async (state, text) => {
    serve([db({ queues: [queue] }), db({ name: 'other', state })])
    await show()
    expect(await screen.findByText(text)).toBeTruthy()
  })

  it.each([
    ['a queue', [db({ queues: [queue] })], false, 10_000],
    ['no queue', [db({})], false, 300_000],
    ['nothing read yet', undefined, false, 300_000],
    ['an unreachable database', [db({ state: 'unreachable' })], false, 60_000],
    ['a failed read', [db({ queues: [queue] })], true, 60_000],
  ])('polls for %s', (_name, databases, failed, ms) => {
    expect(
      queueInterval(databases as QueueDatabase[] | undefined, failed),
    ).toBe(ms)
  })

  it('shows kept failures as a count, not a warning', async () => {
    serve([db({ queues: [{ ...queue, status: 'has_failures' }] })])
    await show()
    expect(await screen.findByText('7 failed jobs kept')).toBeTruthy()
  })

  it('says unknown, not zero, and lists failures on demand', async () => {
    const fetchMock = serve([db({ queues: [queue] })])
    await show()
    expect(await screen.findByText('Workers: unknown')).toBeTruthy()
    expect(screen.getByText('Delayed: unknown')).toBeTruthy()
    expect(screen.getByText('No job is being worked on.')).toBeTruthy()
    expect(await screen.findByText(/under processes/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: /^emails/ }))
    expect(await screen.findByText('boom')).toBeTruthy()
    expect(screen.getByText(/Attempts: unknown/)).toBeTruthy()
    expect(
      fetchMock.mock.calls.some(([url]) =>
        url.endsWith('/queues/cache/emails/failed?prefix=bull'),
      ),
    ).toBe(true)
  })
})
