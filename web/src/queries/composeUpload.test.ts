import { afterEach, describe, expect, it, vi } from 'vitest'
import { ComposeUploadInterrupted, uploadCompose } from './composeUpload'

afterEach(() => {
  vi.unstubAllGlobals()
})

function respond(lines: object[]) {
  const body = lines.map((l) => `${JSON.stringify(l)}\n`).join('')
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(body))),
  )
}

const input = (onLog: (line: string) => void) => ({
  appName: 'shop',
  file: new File(['x'], 'shop.zip'),
  composePath: '',
  onLog,
})

describe('uploadCompose', () => {
  it('passes log lines on and throws the final error', async () => {
    respond([
      {},
      { log: 'building' },
      { done: true, status: 422, body: { error: 'no compose file' } },
    ])
    const onLog = vi.fn()
    await expect(uploadCompose(input(onLog))).rejects.toThrow('no compose file')
    expect(onLog).toHaveBeenCalledWith('building')
  })

  it('does not report success when the stream ends early', async () => {
    respond([{ log: 'building' }])
    await expect(uploadCompose(input(() => {}))).rejects.toThrow()
  })

  it('reads a cut-off line as interrupted', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{"log":"buil'))),
    )
    await expect(uploadCompose(input(() => {}))).rejects.toBeInstanceOf(
      ComposeUploadInterrupted,
    )
  })
})
