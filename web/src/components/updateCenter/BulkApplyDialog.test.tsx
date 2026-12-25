import { act, fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import type { UpdateCenter, UpdateItem } from '../../queries/updateCenter'
import BulkApplyDialog from './BulkApplyDialog'

const item = (over: Partial<UpdateItem>): UpdateItem => ({
  id: 'pg',
  name: 'pg',
  current: 'postgres 16.10',
  target: '16.11',
  risk: 'low',
  undo: { kind: 'backup', note: '' },
  link: '/databases/pg',
  backup: { state: 'yes' },
  can_apply: true,
  bulk: true,
  ...over,
})

const center = (items: UpdateItem[]): UpdateCenter => ({
  classes: [
    {
      class: 'databases',
      status: 'pending',
      pending: items.length,
      unknown: 0,
      checked: 0,
      link: '/databases',
      items,
    },
  ],
  pending_total: items.length,
  unknown_total: 0,
})

function setup(latest: UpdateCenter) {
  const shown = center([
    item({}),
    item({ id: 'old', name: 'old', bulk: false, skip: 'no recent backup' }),
  ])
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') posts.push(url)
      const body = url.endsWith('/update-center')
        ? latest
        : url.endsWith('/upgrade-now')
          ? { id: 'run2' }
          : {
              history: [
                { id: 'run2', state: 'failed', reason: 'verify failed' },
                { id: 'run1', state: 'succeeded' },
              ],
            }
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BulkApplyDialog data={shown} onClose={() => undefined} />
    </QueryClientProvider>,
  )
  return posts
}

// Two databases whose progress reads fail badReads times before they answer.
async function runTwo(badReads: number) {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  const both = center([item({}), item({ id: 'db2', name: 'db2' })])
  const posts: string[] = []
  let reads = 0
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(url)
        return Promise.resolve(new Response('{"id":"run"}'))
      }
      if (url.endsWith('/update-center')) {
        return Promise.resolve(new Response(JSON.stringify(both)))
      }
      reads += 1
      return reads <= badReads
        ? Promise.reject(new TypeError('network down'))
        : Promise.resolve(
            new Response('{"history":[{"id":"run","state":"succeeded"}]}'),
          )
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BulkApplyDialog data={both} onClose={() => undefined} />
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByRole('button', { name: 'Apply (2)' }))
  await act(() => vi.advanceTimersByTimeAsync(30_000))
  return posts
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('BulkApplyDialog', () => {
  it("lists the skipped reason and reports this run's result", async () => {
    const posts = setup(center([item({})]))
    expect(await screen.findByText(/no recent backup/)).toBeInTheDocument()
    fireEvent.click(await screen.findByRole('button', { name: 'Apply (1)' }))
    expect(await screen.findByText('verify failed')).toBeInTheDocument()
    expect(posts).toEqual(['/api/v1/databases/pg/upgrade-now'])
  })

  it('rides out a short outage while a run is followed', async () => {
    const posts = await runTwo(4)
    expect(screen.getAllByText('Updated')).toHaveLength(2)
    expect(posts).toHaveLength(2)
  })

  it('stops when the end of a started run is unknown', async () => {
    const posts = await runTwo(1000)
    expect(screen.getByText('Started, result unknown')).toBeInTheDocument()
    expect(screen.getByText('Not attempted')).toBeInTheDocument()
    expect(posts).toEqual(['/api/v1/databases/pg/upgrade-now'])
  })

  it('refuses an item that changed since the plan was shown', async () => {
    const posts = setup(center([item({ target: '16.12' })]))
    fireEvent.click(await screen.findByRole('button', { name: 'Apply (1)' }))
    expect(
      await screen.findByText('It changed since this plan was shown.'),
    ).toBeInTheDocument()
    expect(posts).toEqual([])
  })
})
