import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { lastXHR, stubXHR } from '../test/fakeXHR'
import { importBundle } from './appBundle'

beforeEach(() => stubXHR())
afterEach(() => vi.unstubAllGlobals())

describe('importBundle', () => {
  it('sends the file as the body with dry run and name in the query', async () => {
    const blob = new Blob(['tar'])
    const pending = importBundle(blob, 'shop2', true)
    const xhr = lastXHR()
    expect(xhr.url).toBe('/api/v1/apps/import-bundle?name=shop2&dry_run=true')
    expect(xhr.body).toBe(blob)
    xhr.respond(200, { app: 'shop', services: [] })
    expect((await pending).app).toBe('shop')
  })

  it('throws the server error and status on a refusal', async () => {
    const pending = importBundle(new Blob(['x']), '', false)
    lastXHR().respond(409, { error: 'exists' })
    await expect(pending).rejects.toMatchObject({
      status: 409,
      message: 'exists',
    })
  })

  it('reports progress and aborts the request', async () => {
    const onProgress = vi.fn()
    const ctrl = new AbortController()
    const pending = importBundle(
      new Blob(['x']),
      '',
      false,
      onProgress,
      ctrl.signal,
    )
    lastXHR().progress(1, 4)
    expect(onProgress).toHaveBeenCalledWith(0.25)
    ctrl.abort()
    await expect(pending).rejects.toMatchObject({ name: 'AbortError' })
    expect(lastXHR().aborted).toBe(true)
  })
})
