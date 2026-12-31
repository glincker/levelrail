import { afterEach, describe, expect, it, vi } from 'vitest'
import { fetchProjectEnv, setProjectEnv } from './projectEnv'
import { isEnvChanged } from './sharedEnvRevision'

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
})
