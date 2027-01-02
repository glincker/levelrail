import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { useDownloadVolumeFolder } from './volumeFiles'

const wrapper = ({ children }: { children: ReactNode }) => (
  <QueryClientProvider client={new QueryClient()}>
    {children}
  </QueryClientProvider>
)

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it('hands the folder archive to the browser without buffering it', async () => {
  const blob = vi.fn()
  const fetchMock = vi.fn<
    (
      url: string,
      init: RequestInit,
    ) => Promise<{ ok: boolean; status: number; blob: typeof blob }>
  >(() => Promise.resolve({ ok: true, status: 200, blob }))
  vi.stubGlobal('fetch', fetchMock)
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => {})

  const { result } = renderHook(() => useDownloadVolumeFolder('web', 'data'), {
    wrapper,
  })
  result.current.mutate('conf/nginx')

  await waitFor(() => expect(result.current.isSuccess).toBe(true))
  const anchor = click.mock.contexts[0] as HTMLAnchorElement
  expect(anchor.download).toBe('nginx.tar.gz')
  expect(anchor.getAttribute('href')).toContain('archive=tar.gz')
  expect(blob).not.toHaveBeenCalled()
  expect(fetchMock.mock.calls[0]?.[1].signal?.aborted).toBe(true)
})

it('reports a refusal and starts no download', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ error: 'folder is too large' }), {
          status: 413,
        }),
      ),
    ),
  )
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click')

  const { result } = renderHook(() => useDownloadVolumeFolder('web', 'data'), {
    wrapper,
  })
  result.current.mutate('conf')

  await waitFor(() => expect(result.current.isError).toBe(true))
  expect(result.current.error?.message).toContain('folder is too large')
  expect(click).not.toHaveBeenCalled()
})
