import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchProjectEnv, setProjectEnv } from './projectEnv'
import { holdEnvRevision, isEnvChanged } from './sharedEnvRevision'

afterEach(() => vi.unstubAllGlobals())

describe('shared env revision', () => {
  it('saves against the revision it read and reports a stale one', async () => {
    const sent: (string | null)[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method !== 'PUT')
          return Promise.resolve(
            new Response('{"A":"1"}', { headers: { ETag: '"r1"' } }),
          )
        sent.push(new Headers(init.headers).get('If-Match'))
        return Promise.resolve(
          new Response('{"error":"changed","code":"env_changed"}', {
            status: 409,
          }),
        )
      }),
    )
    await fetchProjectEnv('p1')
    const error = await setProjectEnv('p1', { A: '2' }).catch((e: unknown) => e)
    expect(sent).toEqual(['"r1"'])
    expect(isEnvChanged(error)).toBe(true)
  })

  it('keeps the revision of an unsaved draft across a refetch', async () => {
    const sent: (string | null)[] = []
    let reads = 0
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          sent.push(new Headers(init.headers).get('If-Match'))
          return Promise.resolve(new Response('{}', { status: 200 }))
        }
        reads += 1
        return Promise.resolve(
          new Response('{}', { headers: { ETag: `"r${String(reads)}"` } }),
        )
      }),
    )
    await fetchProjectEnv('p2')
    holdEnvRevision('/api/v1/projects/p2/env', true)
    await fetchProjectEnv('p2')
    await setProjectEnv('p2', { A: '2' })
    expect(sent).toEqual(['"r1"'])
  })
})
