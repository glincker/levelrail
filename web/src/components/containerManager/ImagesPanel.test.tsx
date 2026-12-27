import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ImageRemoveDialog, ImagesPanel } from './ImagesPanel'
import type { ImageEntry } from '@/queries/imageInventory'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const image: ImageEntry = {
  id: 'sha256:abc',
  tags: ['web:1'],
  size_bytes: 2048,
  shared_bytes: 0,
  containers: 0,
  created_at: '2026-01-02T03:04:05Z',
  apps: [],
  protected: false,
  unmanaged: false,
  in_use: false,
  removable: true,
}

function wrap(ui: React.ReactNode) {
  render(
    <QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('images tab', () => {
  it('lists image tags, size and usage', async () => {
    const inventory = { node: '', images: [image], totals: {} }
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify(inventory), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    )
    wrap(<ImagesPanel />)
    expect((await screen.findAllByText('web:1')).length).toBeGreaterThan(0)
    expect(screen.getAllByText('images.inUseNo').length).toBeGreaterThan(0)
  })

  it('removes one image by id after the confirm', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ removed: [image.id], failed: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    wrap(<ImageRemoveDialog image={image} onClose={vi.fn()} />)
    await userEvent.click(screen.getByRole('button', { name: 'images.remove' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).toBe('/api/v1/images/remove')
    expect(JSON.parse(init.body as string)).toEqual({
      node: '',
      ids: [image.id],
    })
  })

  it('says how much removing an image frees', () => {
    wrap(<ImageRemoveDialog image={image} onClose={vi.fn()} />)
    expect(screen.getByText(/imageFrees|frees about/)).toBeInTheDocument()
  })
})
