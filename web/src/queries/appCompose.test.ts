import { afterEach, describe, expect, it, vi } from 'vitest'
import { downloadAppCompose } from './appCompose'

describe('downloadAppCompose', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('saves the archive under the server file name', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response('tar', {
          headers: {
            'Content-Disposition': 'attachment; filename="app-web-compose.tar"',
          },
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    URL.createObjectURL = vi.fn(() => 'blob:x')
    URL.revokeObjectURL = vi.fn()
    let saved = ''
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      saved = this.download
    })
    await downloadAppCompose('web')
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/export?format=compose',
    )
    expect(saved).toBe('app-web-compose.tar')
  })

  it('throws the server message', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'export refused: bad name' }), {
            status: 422,
          }),
        ),
      ),
    )
    await expect(downloadAppCompose('web')).rejects.toThrow('export refused')
  })
})
