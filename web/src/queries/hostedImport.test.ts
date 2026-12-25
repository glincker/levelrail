import { afterEach, describe, expect, it, vi } from 'vitest'
import { preflightHostedImport, runHostedImport } from './hostedImport'

const body = {
  url: 'postgres://u:fake-pass@db.example.com/app',
  writes_frozen: true,
  allow_large: false,
  create_missing_roles: false,
}

afterEach(() => vi.unstubAllGlobals())

function stub(status: number, payload: unknown) {
  const mock = vi.fn((url: string, init?: RequestInit) => {
    void url
    void init
    return Promise.resolve(
      new Response(JSON.stringify(payload), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  vi.stubGlobal('fetch', mock)
  return mock
}

describe('hosted import calls', () => {
  it('sends the source in the body and never in the path', async () => {
    const mock = stub(200, { blocked: false, checks: [] })
    await preflightHostedImport('my db', body)
    await runHostedImport('my db', body)
    expect(mock.mock.calls.map(([u]) => u)).toEqual([
      '/api/v1/imports/platform/databases/my%20db/hosted/preflight',
      '/api/v1/imports/platform/databases/my%20db/hosted/run',
    ])
    expect(JSON.parse(mock.mock.calls[0]?.[1]?.body as string)).toEqual(body)
  })

  it('raises the server reason', async () => {
    stub(409, { error: 'writes are not frozen' })
    await expect(runHostedImport('main', body)).rejects.toThrow(
      'writes are not frozen',
    )
  })
})
