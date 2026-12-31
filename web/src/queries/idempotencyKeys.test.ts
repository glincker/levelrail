import { afterEach, describe, expect, it, vi } from 'vitest'
import { restartApp } from './apps'
import { triggerBackup } from './backupHistory'
import { createDatabase, restartDatabase } from './databases'
import { startOneShotJob } from './oneShotJob'
import { runScheduledTaskNow } from './scheduledTasks'

const ok = () => Promise.resolve(new Response('{}', { status: 200 }))

function stubFetch() {
  const fetchMock = vi.fn<typeof fetch>(ok)
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function sentKeys(fetchMock: ReturnType<typeof stubFetch>) {
  return fetchMock.mock.calls.map(
    ([, init]) => new Headers(init?.headers).get('Idempotency-Key') ?? '',
  )
}

describe('idempotency keys', () => {
  afterEach(() => vi.unstubAllGlobals())

  it.each([
    ['job run now', () => runScheduledTaskNow('web', 'j1')],
    ['one-off job', () => startOneShotJob('web', ['ls'])],
    ['app restart', () => restartApp('web')],
    ['database restart', () => restartDatabase('db')],
    ['database create', () => createDatabase({ name: 'db' } as never)],
    ['backup now', () => triggerBackup('db', { target_id: 't1' })],
  ])('%s sends a new key per click', async (_name, send) => {
    const fetchMock = stubFetch()
    await send()
    await send()
    const [first, second] = sentKeys(fetchMock)
    expect(first).toMatch(/^[0-9a-f]{32}$/)
    expect(second).not.toBe(first)
  })

  it('reuses the key after a network error until the server answers', async () => {
    const fetchMock = stubFetch()
    fetchMock.mockRejectedValueOnce(new TypeError('network'))
    await expect(restartApp('web')).rejects.toThrow('network')
    await restartApp('web')
    await restartApp('web')
    const [lost, resent, next] = sentKeys(fetchMock)
    expect(resent).toBe(lost)
    expect(next).not.toBe(lost)
  })
})
