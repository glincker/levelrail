import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fetchNodes } from '../queries/nodes'
import { setStoredUsername, clearStoredUsername } from './authStore'
import { resetRootAccessCache } from './rootAccess'

function stub(abilities: string[]) {
  const calls: string[] = []
  vi.stubGlobal('fetch', (url: string) => {
    calls.push(url)
    const body = url === '/api/v1/users' ? [{ email: 'a@b.c', abilities }] : []
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
  })
  return calls
}

describe('root-only reads', () => {
  beforeEach(() => {
    resetRootAccessCache()
    setStoredUsername('a@b.c')
  })
  afterEach(() => {
    clearStoredUsername()
    vi.unstubAllGlobals()
  })

  it('are not requested for a signed-in operator', async () => {
    const calls = stub(['read', 'deploy', 'write'])
    await expect(fetchNodes()).resolves.toEqual([])
    await fetchNodes()
    expect(calls).toEqual(['/api/v1/users'])
  })

  it('are requested for root', async () => {
    const calls = stub(['root'])
    await fetchNodes()
    expect(calls).toContain('/api/v1/nodes')
  })
})
