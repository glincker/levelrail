import { afterEach, describe, expect, it, vi } from 'vitest'
import { addNotifyTargetToApps } from '../../queries/deployNotify'

afterEach(() => {
  vi.unstubAllGlobals()
})

function reply(status: number, body: unknown): Response {
  return {
    ok: status < 400,
    status,
    statusText: '',
    headers: new Headers(),
    json: () => Promise.resolve(body),
    text: () => Promise.resolve(JSON.stringify(body)),
  } as unknown as Response
}

describe('addNotifyTargetToApps', () => {
  it('skips apps that have the channel and lists the ones that failed', async () => {
    const posted: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const app = url.split('/')[4] ?? ''
        if (init?.method === 'POST') {
          if (app === 'broken') {
            return Promise.resolve(reply(500, { error: 'boom' }))
          }
          posted.push(app)
          return Promise.resolve(reply(201, { id: 't' }))
        }
        return Promise.resolve(
          reply(200, app === 'has' ? [{ channel_id: 'c1' }] : []),
        )
      }),
    )
    const failed = await addNotifyTargetToApps(['has', 'fresh', 'broken'], {
      channel_id: 'c1',
      enabled: true,
    })
    expect(posted).toEqual(['fresh'])
    expect(failed.map((f) => f.app)).toEqual(['broken'])
  })
})
