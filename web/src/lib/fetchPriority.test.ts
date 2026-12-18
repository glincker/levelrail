import { QueryClient } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { createApiGate } from './apiGate'
import { fetchInit } from './fetchPriority'

describe('background fetch priority', () => {
  it('is low only once the query already has data', () => {
    const client = new QueryClient()
    const queryKey = ['apps', 'summary']
    expect(fetchInit({ client, queryKey }).priority).toBeUndefined()
    client.setQueryData(queryKey, { total: 1 })
    expect(fetchInit({ client, queryKey }).priority).toBe('low')
  })

  it('sends deferred gate calls at low priority and critical ones untouched', async () => {
    const seen: Array<RequestInit | undefined> = []
    const base: typeof fetch = (_input, init) => {
      seen.push(init)
      return Promise.resolve(new Response('{}'))
    }
    const gate = createApiGate({ base, pathname: '/nodes', staggerMs: 0 })
    const critical = gate.fetch('/api/v1/nodes')
    const deferred = gate.fetch('/api/v1/inbox/unread-count')
    await critical
    gate.firstPaint()
    await deferred
    expect(seen[0]?.priority).toBeUndefined()
    expect(seen[1]?.priority).toBe('low')
  })

  it('starts sibling queries together instead of in a chain', async () => {
    const client = new QueryClient()
    const started: string[] = []
    const run = (key: string) =>
      client.prefetchQuery({
        queryKey: [key],
        queryFn: () => {
          started.push(key)
          return Promise.resolve(key)
        },
      })
    const all = Promise.all([run('list'), run('lane'), run('summary')])
    expect(started).toEqual(['list', 'lane', 'summary'])
    await all
  })
})
